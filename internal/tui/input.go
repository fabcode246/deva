package tui

// textInput is a single-line editable value with a cursor position.
type textInput struct {
	value []rune
	pos   int
}

func newTextInput(s string) textInput {
	r := []rune(s)
	return textInput{value: r, pos: len(r)}
}

func (t *textInput) String() string { return string(t.value) }

func (t *textInput) set(s string) {
	t.value = []rune(s)
	t.pos = len(t.value)
}

func (t *textInput) insert(s string) {
	if s == "" {
		return
	}
	if t.pos < 0 {
		t.pos = 0
	}
	if t.pos > len(t.value) {
		t.pos = len(t.value)
	}
	rs := []rune(s)
	out := make([]rune, 0, len(t.value)+len(rs))
	out = append(out, t.value[:t.pos]...)
	out = append(out, rs...)
	out = append(out, t.value[t.pos:]...)
	t.value = out
	t.pos += len(rs)
}

func (t *textInput) backspace() {
	if t.pos <= 0 || len(t.value) == 0 {
		return
	}
	if t.pos > len(t.value) {
		t.pos = len(t.value)
	}
	t.value = append(t.value[:t.pos-1], t.value[t.pos:]...)
	t.pos--
}

func (t *textInput) delete() {
	if t.pos < 0 || t.pos >= len(t.value) {
		return
	}
	t.value = append(t.value[:t.pos], t.value[t.pos+1:]...)
}

func (t *textInput) left() {
	if t.pos > 0 {
		t.pos--
	}
}

func (t *textInput) right() {
	if t.pos < len(t.value) {
		t.pos++
	}
}

func (t *textInput) home() { t.pos = 0 }

func (t *textInput) end() { t.pos = len(t.value) }

// withCursor renders the value with a block cursor at the current position.
func (t *textInput) withCursor() string {
	pos := t.pos
	if pos < 0 {
		pos = 0
	}
	if pos > len(t.value) {
		pos = len(t.value)
	}
	out := make([]rune, 0, len(t.value)+1)
	out = append(out, t.value[:pos]...)
	out = append(out, '▌')
	out = append(out, t.value[pos:]...)
	return string(out)
}
