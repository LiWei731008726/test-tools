package main

import (
	"testing"

	"github.com/vivaui/viva/components"
)

func assertValidOrderedRuns(t *testing.T, line string, runs []components.CodeEditorRun) {
	t.Helper()
	prevEnd := 0
	for i, r := range runs {
		if r.Start < 0 || r.End > len(line) || r.Start >= r.End {
			t.Fatalf("run[%d] out of bounds for line %q (len=%d): %+v", i, line, len(line), r)
		}
		if r.Start < prevEnd {
			t.Fatalf("run[%d] overlaps or out of order (prevEnd=%d): %+v", i, prevEnd, r)
		}
		prevEnd = r.End
	}
}

func TestHighlightJSONLine(t *testing.T) {
	darkPal := getSyntaxPalette(true)
	lightPal := getSyntaxPalette(false)

	line := `  "soNbr": "中文\"{{uuid}}\"", "count": -42.5, "ok": true, "err": null, "seq": {{seq}} }`
	runs := highlightCodeLine("json", line, true, nil)
	assertValidOrderedRuns(t, line, runs)

	if len(runs) < 8 {
		t.Fatalf("expected rich token runs, got %d: %+v", len(runs), runs)
	}

	// 验证 Key 与模板变量与数值/布尔/null 颜色
	foundKey := false
	foundVar := false
	foundNum := false
	foundBool := false
	foundNull := false
	for _, r := range runs {
		seg := line[r.Start:r.End]
		switch seg {
		case `"soNbr"`:
			if r.Color != darkPal.key {
				t.Fatalf("expected key color for %s", seg)
			}
			foundKey = true
		case `{{uuid}}`, `{{seq}}`:
			if r.Color != darkPal.templateVar {
				t.Fatalf("expected templateVar color for %s", seg)
			}
			foundVar = true
		case `-42.5`:
			if r.Color != darkPal.number {
				t.Fatalf("expected number color for %s", seg)
			}
			foundNum = true
		case `true`:
			if r.Color != darkPal.boolean {
				t.Fatalf("expected boolean color for %s", seg)
			}
			foundBool = true
		case `null`:
			if r.Color != darkPal.nullVal || !r.Italic {
				t.Fatalf("expected italic nullVal for %s, got %+v", seg, r)
			}
			foundNull = true
		}
	}
	if !foundKey || !foundVar || !foundNum || !foundBool || !foundNull {
		t.Fatalf("missing expected JSON token highlights: key=%v var=%v num=%v bool=%v null=%v",
			foundKey, foundVar, foundNum, foundBool, foundNull)
	}

	// 验证浅色主题会切换不同配色
	lightRuns := highlightCodeLine("json", line, false, nil)
	assertValidOrderedRuns(t, line, lightRuns)
	if lightRuns[0].Color == darkPal.key || lightRuns[0].Color != lightPal.key {
		t.Fatalf("expected light theme key color to differ from dark theme")
	}
}

func TestHighlightXMLLine(t *testing.T) {
	pal := getSyntaxPalette(true)
	line := `<ns:GiftReq id="123"><!-- 注释 -->{{uuid}}</ns:GiftReq>`
	runs := highlightCodeLine("xml", line, true, nil)
	assertValidOrderedRuns(t, line, runs)

	foundTag := false
	foundAttr := false
	foundComment := false
	foundVar := false
	for _, r := range runs {
		seg := line[r.Start:r.End]
		switch seg {
		case `<ns:GiftReq`, `</ns:GiftReq`:
			if r.Color == pal.xmlTag {
				foundTag = true
			}
		case `id`:
			if r.Color == pal.xmlAttr {
				foundAttr = true
			}
		case `<!-- 注释 -->`:
			if r.Color == pal.xmlComment && r.Italic {
				foundComment = true
			}
		case `{{uuid}}`:
			if r.Color == pal.templateVar {
				foundVar = true
			}
		}
	}
	if !foundTag || !foundAttr || !foundComment || !foundVar {
		t.Fatalf("missing XML highlights: tag=%v attr=%v comment=%v var=%v", foundTag, foundAttr, foundComment, foundVar)
	}
}

func TestValidateJSONPayload(t *testing.T) {
	cases := []struct {
		name  string
		input string
		valid bool
	}{
		{"empty", "   ", true},
		{"normal", `{"a":1,"b":"ok"}`, true},
		{"with unquoted template var", `{"seq": {{seq}}, "ts": {{timestamp}}, "id": "{{uuid}}"}`, true},
		{"invalid trailing comma", `{"a":1,}`, false},
		{"unclosed brace", `{"a": 1`, false},
	}
	for _, tc := range cases {
		ok, errMsg := validateJSONPayload(tc.input)
		if ok != tc.valid {
			t.Fatalf("%s: expected valid=%v, got %v (err=%s)", tc.name, tc.valid, ok, errMsg)
		}
	}
}
