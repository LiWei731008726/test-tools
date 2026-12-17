package main

import (
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
	"github.com/vivaui/viva/window"
)

var jsonCodeOptions = text.CodeOptions{
	TabWidth:    2,
	HardTabs:    false,
	AutoIndent:  true,
	AutoClose:   true,
	IndentAfter: "{[(",
}

// SyntaxCodeEditor 封装 Viva 原生 codeeditor.Editor 与 text.Editor，提供语法高亮、行号与平滑双向同步
type SyntaxCodeEditor struct {
	doc            *text.Editor
	view           *codeeditor.Editor
	input          window.TextInput
	readOnly       bool
	dragging       bool
	lastDocValue   string
	lastModelValue string
	isDark         func() bool
}

// newSyntaxCodeEditor 创建语法高亮代码编辑器实例（不可值拷贝，需以指针持有）
func newSyntaxCodeEditor(initial string, readOnly bool, isDark func() bool) *SyntaxCodeEditor {
	doc := text.NewEditor(initial)
	if !readOnly {
		doc.SetCode(jsonCodeOptions)
	}
	view := codeeditor.New(doc)
	view.Snapshot = components.CodeEditorSnapshot{
		LineNumbers:           true,
		CurrentLine:           !readOnly,
		MatchBrackets:         true,
		ShowIndentGuides:      true,
		ShowCaret:             !readOnly,
		ReadOnly:              readOnly,
		TabWidth:              2,
		FontSize:              13,
		Wrap:                  true,
		ScrollbarID:           codeeditor.Shown,
		HorizontalScrollbarID: codeeditor.Shown,
		Highlight: func(lang, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
			dark := true
			if isDark != nil {
				dark = isDark()
			}
			return highlightCodeLine(lang, line, dark, dst)
		},
	}

	ed := &SyntaxCodeEditor{
		doc:            doc,
		view:           view,
		readOnly:       readOnly,
		lastDocValue:   initial,
		lastModelValue: initial,
		isDark:         isDark,
	}

	view.Key = ed.onKey
	view.Pointer = ed.onPointer
	view.Text = ed.onText
	return ed
}

func (ed *SyntaxCodeEditor) onKey(event gfx.KeyEvent) gfx.EventResult {
	if event.Release {
		return gfx.EventResult{}
	}
	// 放行 Ctrl/Cmd+Enter 以便全局快捷键直接触发发送请求
	primary := event.Modifiers&(gfx.ModifierControl|gfx.ModifierMeta) != 0
	if primary && event.Key == gfx.KeyEnter {
		return gfx.EventResult{}
	}
	if !ed.readOnly {
		if cmd, ok := components.CodeEditorCommandForKey(event); ok && cmd.Apply(ed.doc) {
			ed.view.Code.Reveal(ed.doc.ByteOffset(ed.doc.Caret()))
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	movement, extend := components.TextareaMovementForKey(event.Key, event.Modifiers)
	if movement == components.TextareaMoveNone {
		return gfx.EventResult{}
	}
	val := ed.doc.String()
	to := ed.view.Code.Move(val, ed.doc.ByteOffset(ed.doc.Caret()), movement)
	if to > len(val) {
		to = len(val)
	}
	ed.doc.MoveTo(utf8.RuneCountInString(val[:to]), extend)
	ed.view.Code.Reveal(ed.doc.ByteOffset(ed.doc.Caret()))
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (ed *SyntaxCodeEditor) onPointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		if offset, ok := ed.view.Code.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok {
			val := ed.doc.String()
			if offset > len(val) {
				offset = len(val)
			}
			extend := event.Modifiers&gfx.ModifierShift != 0
			ed.doc.MoveTo(utf8.RuneCountInString(val[:offset]), extend)
			ed.dragging = true
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.PointerMove:
		if ed.dragging {
			if offset, ok := ed.view.Code.OffsetAt(gfx.Point{X: event.X, Y: event.Y}); ok {
				val := ed.doc.String()
				if offset > len(val) {
					offset = len(val)
				}
				ed.doc.MoveTo(utf8.RuneCountInString(val[:offset]), true)
				ed.view.Code.Reveal(offset)
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
	case gfx.PointerUp:
		if ed.dragging {
			ed.dragging = false
			return gfx.EventResult{Handled: true}
		}
	}
	return gfx.EventResult{}
}

func (ed *SyntaxCodeEditor) onText(ctx window.TextInputContext) *window.TextInput {
	bounds := ctx.TextBounds
	if caretRect, ok := ed.view.Code.CaretBounds(); ok && caretRect.Height > 0 {
		bounds = caretRect
	}
	if !ed.readOnly {
		ed.input = window.TextInput{
			Bounds:             bounds,
			FontSize:           13,
			Editor:             ed.doc,
			HideNativeOverlays: true,
		}
		return &ed.input
	}

	ed.input = window.TextInput{
		Bounds:             bounds,
		FontSize:           13,
		HideNativeOverlays: true,
		CopyOverride:       true,
		CopyText: func() string {
			sel := ed.doc.Selection()
			if sel.Start == sel.End {
				return ""
			}
			val := ed.doc.String()
			s := ed.doc.ByteOffset(sel.Start)
			e := ed.doc.ByteOffset(sel.End)
			if s > e {
				s, e = e, s
			}
			if s < 0 {
				s = 0
			}
			if e > len(val) {
				e = len(val)
			}
			return val[s:e]
		},
		CanCut: func() bool { return false },
		State:  ed.readOnlyState(),
		OnEvent: func(ev window.TextEvent) (window.TextState, error) {
			if ev.Kind == window.TextCommandEvent && ev.Command == window.TextSelectAll {
				ed.doc.SetSelection(text.Range{Start: 0, End: ed.doc.RuneCount()})
			} else if ev.Kind == window.TextSetSelection {
				ed.doc.SetSelection(text.Range{Start: ev.Selection.Start, End: ev.Selection.End})
			}
			return ed.readOnlyState(), nil
		},
	}
	return &ed.input
}

func (ed *SyntaxCodeEditor) readOnlyState() window.TextState {
	sel := ed.doc.Selection()
	start, end := sel.Start, sel.End
	reversed := false
	if start > end {
		start, end = end, start
		reversed = true
	}
	return window.TextState{
		Value:             ed.doc.String(),
		Selection:         window.TextRange{Start: start, End: end},
		SelectionReversed: reversed,
	}
}

func (ed *SyntaxCodeEditor) resetDocument(value string) {
	ed.doc = text.NewEditor(value)
	if !ed.readOnly {
		ed.doc.SetCode(jsonCodeOptions)
	}
	ed.view.Document = ed.doc
	ed.view.Code.SetScrollX(0)
	ed.view.Code.SetScrollY(0)
	ed.lastDocValue = value
	ed.lastModelValue = value
}

// PullInto 将用户在编辑器内的新修改同步回业务字符串
func (ed *SyntaxCodeEditor) PullInto(target *string) {
	if ed == nil || target == nil || ed.readOnly {
		return
	}
	cur := ed.doc.String()
	if cur != ed.lastDocValue {
		*target = cur
		ed.lastDocValue = cur
		ed.lastModelValue = cur
	}
}

// SyncTwoWay 在渲染前执行编辑器与业务字符串之间的双向增量同步
func (ed *SyntaxCodeEditor) SyncTwoWay(target *string) {
	if ed == nil || target == nil {
		return
	}
	ed.PullInto(target)
	if *target != ed.lastModelValue {
		ed.resetDocument(*target)
	}
}

// SyncReadOnly 将只读响应文本同步到代码视图（仅在内容变化时重置滚动条）
func (ed *SyntaxCodeEditor) SyncReadOnly(value string) {
	if ed == nil {
		return
	}
	if value != ed.lastDocValue {
		ed.resetDocument(value)
	}
}

// InsertAtCaret 在当前光标位置插入模板变量或文本，并返回更新后的完整文本
func (ed *SyntaxCodeEditor) InsertAtCaret(s string) string {
	if ed == nil || ed.readOnly {
		return ""
	}
	ed.doc.Insert(s)
	cur := ed.doc.String()
	ed.lastDocValue = cur
	ed.lastModelValue = cur
	ed.view.Code.Reveal(ed.doc.ByteOffset(ed.doc.Caret()))
	return cur
}

// Render 声明语法高亮代码编辑器控件
func (ed *SyntaxCodeEditor) Render(label, lang, placeholder string, wrap bool, caretColor gfx.Color) ui.Box {
	ed.view.Snapshot.Language = lang
	ed.view.Snapshot.Placeholder = placeholder
	ed.view.Snapshot.Wrap = wrap
	ed.view.Snapshot.CaretColor = caretColor
	return codeeditor.View(label, ed.view)
}
