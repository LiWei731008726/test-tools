package main

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

// syntaxPalette 定义代码编辑器在不同明暗主题下的语法配色表
type syntaxPalette struct {
	key         gfx.Color
	str         gfx.Color
	number      gfx.Color
	boolean     gfx.Color
	nullVal     gfx.Color
	templateVar gfx.Color
	brace       gfx.Color
	punct       gfx.Color
	xmlTag      gfx.Color
	xmlAttr     gfx.Color
	xmlComment  gfx.Color
	errLine     gfx.Color
}

func getSyntaxPalette(dark bool) syntaxPalette {
	if dark {
		return syntaxPalette{
			key:         gfx.RGB24(0x7DD3FC), // 天青蓝
			str:         gfx.RGB24(0x86EFAC), // 薄荷绿
			number:      gfx.RGB24(0xFDBA74), // 暖琥珀
			boolean:     gfx.RGB24(0xC4B5FD), // 柔紫罗兰
			nullVal:     gfx.RGB24(0xFCA5A5), // 珊瑚粉
			templateVar: gfx.RGB24(0xF472B6), // 亮洋红
			brace:       gfx.RGB24(0x93C5FD), // 浅蓝括号
			punct:       gfx.RGB24(0x64748B), // 岩灰标点
			xmlTag:      gfx.RGB24(0x60A5FA), // XML 标签蓝
			xmlAttr:     gfx.RGB24(0xC4B5FD), // XML 属性紫
			xmlComment:  gfx.RGB24(0x64748B), // XML 注释灰
			errLine:     gfx.RGB24(0xFB7185), // 错误玫瑰红
		}
	}
	return syntaxPalette{
		key:         gfx.RGB24(0x0369A1), // 深海蓝
		str:         gfx.RGB24(0x15803D), // 翠绿
		number:      gfx.RGB24(0xC2410C), // 焦糖橙
		boolean:     gfx.RGB24(0x7C3AED), // 紫罗兰
		nullVal:     gfx.RGB24(0xBE123C), // 绯红
		templateVar: gfx.RGB24(0xDB2777), // 洋红
		brace:       gfx.RGB24(0x2563EB), // 电光蓝
		punct:       gfx.RGB24(0x94A3B8), // 浅岩灰
		xmlTag:      gfx.RGB24(0x1D4ED8), // XML 标签蓝
		xmlAttr:     gfx.RGB24(0x7C3AED), // XML 属性紫
		xmlComment:  gfx.RGB24(0x64748B), // XML 注释灰
		errLine:     gfx.RGB24(0xE11D48), // 错误绯红
	}
}

// detectCodeLanguage 根据项目类型与文本内容特征判断语法高亮语言
func detectCodeLanguage(projectType, payload string) string {
	trimmed := strings.TrimSpace(payload)
	if projectType == "soap" || strings.HasPrefix(trimmed, "<") {
		return "xml"
	}
	return "json"
}

var unquotedTemplateVarRe = regexp.MustCompile(`\{\{[a-zA-Z0-9_.-]+\}\}`)

// validateJSONPayload 校验 JSON 文本合法性（允许未加引号的 {{seq}} 等动态模板变量）
func validateJSONPayload(s string) (bool, string) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true, ""
	}
	if json.Valid([]byte(trimmed)) {
		return true, ""
	}
	// 将字符串外部或未加引号的模板变量占位符临时替换为数字 0 再校验
	sanitized := replaceUnquotedTemplateVars(trimmed)
	if json.Valid([]byte(sanitized)) {
		return true, ""
	}
	var dummy interface{}
	if err := json.Unmarshal([]byte(sanitized), &dummy); err != nil {
		return false, err.Error()
	}
	return true, ""
}

// replaceUnquotedTemplateVars 仅替换 JSON 字符串字面量之外的 {{var}} 为 0
func replaceUnquotedTemplateVars(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inString := false
	for i := 0; i < len(s); {
		ch := s[i]
		if ch == '"' {
			escaped := false
			for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
				escaped = !escaped
			}
			if !escaped {
				inString = !inString
			}
			b.WriteByte(ch)
			i++
			continue
		}
		if !inString && i+1 < len(s) && s[i] == '{' && s[i+1] == '{' {
			if end := strings.Index(s[i+2:], "}}"); end >= 0 {
				token := s[i : i+2+end+2]
				if unquotedTemplateVarRe.MatchString(token) {
					b.WriteByte('0')
					i += len(token)
					continue
				}
			}
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

// highlightCodeLine 对单行文本执行 JSON 或 XML 语法高亮，严格保证返回的 Run 递增且互不重叠
func highlightCodeLine(language, line string, dark bool, dst []components.CodeEditorRun) []components.CodeEditorRun {
	if line == "" {
		return dst
	}
	pal := getSyntaxPalette(dark)
	if language == "xml" {
		return highlightXMLLine(line, pal, dst)
	}
	return highlightJSONLine(line, pal, dst)
}

func appendRun(dst []components.CodeEditorRun, lineLen, start, end int, color gfx.Color, italic bool) []components.CodeEditorRun {
	if start < 0 {
		start = 0
	}
	if end > lineLen {
		end = lineLen
	}
	if start >= end {
		return dst
	}
	if n := len(dst); n > 0 && start < dst[n-1].End {
		start = dst[n-1].End
		if start >= end {
			return dst
		}
	}
	return append(dst, components.CodeEditorRun{
		Start:  start,
		End:    end,
		Color:  color,
		Italic: italic,
	})
}

// appendWithTemplateVars 在一段连续文本中拆分并高亮 {{...}} 模板变量
func appendWithTemplateVars(dst []components.CodeEditorRun, line string, start, end int, baseColor gfx.Color, pal syntaxPalette) []components.CodeEditorRun {
	pos := start
	for pos < end {
		rel := strings.Index(line[pos:end], "{{")
		if rel < 0 {
			return appendRun(dst, len(line), pos, end, baseColor, false)
		}
		varStart := pos + rel
		closeRel := strings.Index(line[varStart+2:end], "}}")
		if closeRel < 0 {
			return appendRun(dst, len(line), pos, end, baseColor, false)
		}
		varEnd := varStart + 2 + closeRel + 2
		if varStart > pos {
			dst = appendRun(dst, len(line), pos, varStart, baseColor, false)
		}
		dst = appendRun(dst, len(line), varStart, varEnd, pal.templateVar, false)
		pos = varEnd
	}
	return dst
}

func highlightJSONLine(line string, pal syntaxPalette, dst []components.CodeEditorRun) []components.CodeEditorRun {
	n := len(line)
	// 若是批量/单次错误头行（ERROR: ...），整体使用错误色突出显示
	if strings.HasPrefix(line, "ERROR:") {
		return appendRun(dst, n, 0, n, pal.errLine, false)
	}

	i := 0
	for i < n {
		b := line[i]
		switch {
		case b == ' ' || b == '\t' || b == '\r':
			i++
		case b == '"':
			// 扫描字符串字面量，处理反斜杠转义
			start := i
			i++
			for i < n {
				if line[i] == '\\' {
					i += 2
					continue
				}
				if line[i] == '"' {
					i++
					break
				}
				i++
			}
			end := i
			if end > n {
				end = n
			}
			// 判断闭合引号后跳过空白是否紧跟冒号 ':'，以此区分 Key 与 String 值
			k := end
			for k < n && (line[k] == ' ' || line[k] == '\t') {
				k++
			}
			if k < n && line[k] == ':' {
				dst = appendRun(dst, n, start, end, pal.key, false)
			} else {
				dst = appendWithTemplateVars(dst, line, start, end, pal.str, pal)
			}
		case b == '{' && i+1 < n && line[i+1] == '{':
			if closeRel := strings.Index(line[i+2:], "}}"); closeRel >= 0 {
				end := i + 2 + closeRel + 2
				dst = appendRun(dst, n, i, end, pal.templateVar, false)
				i = end
			} else {
				dst = appendRun(dst, n, i, i+1, pal.brace, false)
				i++
			}
		case b == '{' || b == '}' || b == '[' || b == ']':
			dst = appendRun(dst, n, i, i+1, pal.brace, false)
			i++
		case b == ':' || b == ',':
			dst = appendRun(dst, n, i, i+1, pal.punct, false)
			i++
		case b == '-' || (b >= '0' && b <= '9'):
			start := i
			if b == '-' {
				i++
			}
			for i < n && ((line[i] >= '0' && line[i] <= '9') || line[i] == '.' || line[i] == 'e' || line[i] == 'E' || line[i] == '+' || line[i] == '-') {
				i++
			}
			dst = appendRun(dst, n, start, i, pal.number, false)
		case isIdentStart(b):
			start := i
			for i < n && isIdentPart(line[i]) {
				i++
			}
			word := line[start:i]
			switch word {
			case "true", "false":
				dst = appendRun(dst, n, start, i, pal.boolean, false)
			case "null":
				dst = appendRun(dst, n, start, i, pal.nullVal, true)
			}
		default:
			i++
		}
	}
	return dst
}

func highlightXMLLine(line string, pal syntaxPalette, dst []components.CodeEditorRun) []components.CodeEditorRun {
	n := len(line)
	if strings.HasPrefix(line, "ERROR:") {
		return appendRun(dst, n, 0, n, pal.errLine, false)
	}

	i := 0
	for i < n {
		if line[i] == '<' {
			// XML 注释 <!-- ... -->
			if strings.HasPrefix(line[i:], "<!--") {
				end := n
				if closeIdx := strings.Index(line[i+4:], "-->"); closeIdx >= 0 {
					end = i + 4 + closeIdx + 3
				}
				dst = appendRun(dst, n, i, end, pal.xmlComment, true)
				i = end
				continue
			}
			// XML 声明 <?...?>
			if strings.HasPrefix(line[i:], "<?") {
				end := n
				if closeIdx := strings.Index(line[i+2:], "?>"); closeIdx >= 0 {
					end = i + 2 + closeIdx + 2
				}
				dst = appendRun(dst, n, i, end, pal.xmlComment, false)
				i = end
				continue
			}
			// 开始/结束标签 <tag ...> 或 </tag>
			tagStart := i
			i++
			if i < n && line[i] == '/' {
				i++
			}
			for i < n && !isXMLSep(line[i]) {
				i++
			}
			dst = appendRun(dst, n, tagStart, i, pal.xmlTag, false)

			// 扫描标签内部属性直到 '>' 或行尾
			for i < n {
				b := line[i]
				if b == ' ' || b == '\t' {
					i++
					continue
				}
				if b == '/' && i+1 < n && line[i+1] == '>' {
					dst = appendRun(dst, n, i, i+2, pal.xmlTag, false)
					i += 2
					break
				}
				if b == '>' {
					dst = appendRun(dst, n, i, i+1, pal.xmlTag, false)
					i++
					break
				}
				if b == '=' {
					dst = appendRun(dst, n, i, i+1, pal.punct, false)
					i++
					continue
				}
				if b == '"' || b == '\'' {
					quote := b
					qStart := i
					i++
					for i < n && line[i] != quote {
						i++
					}
					if i < n && line[i] == quote {
						i++
					}
					dst = appendWithTemplateVars(dst, line, qStart, i, pal.str, pal)
					continue
				}
				// 属性名
				attrStart := i
				for i < n && !isXMLSep(line[i]) && line[i] != '=' {
					i++
				}
				dst = appendRun(dst, n, attrStart, i, pal.xmlAttr, false)
			}
			continue
		}

		// 标签外文本（提取 {{...}} 模板变量高亮）
		nextTag := strings.IndexByte(line[i:], '<')
		textEnd := n
		if nextTag >= 0 {
			textEnd = i + nextTag
		}
		if textEnd > i {
			pos := i
			for pos < textEnd {
				rel := strings.Index(line[pos:textEnd], "{{")
				if rel < 0 {
					break
				}
				varStart := pos + rel
				closeRel := strings.Index(line[varStart+2:textEnd], "}}")
				if closeRel < 0 {
					break
				}
				varEnd := varStart + 2 + closeRel + 2
				dst = appendRun(dst, n, varStart, varEnd, pal.templateVar, false)
				pos = varEnd
			}
			i = textEnd
		} else {
			i++
		}
	}
	return dst
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}

func isXMLSep(b byte) bool {
	return b == ' ' || b == '\t' || b == '>' || b == '/' || b == '\r'
}
