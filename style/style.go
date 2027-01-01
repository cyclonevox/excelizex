package style

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Style is a named excelize style definition.
type Style interface {
	Name() string
	ExcelStyle() *excelize.Style
	Append(other Style) Style
}

// DefaultStyle is a concrete Style built from an excelize.Style.
type DefaultStyle struct {
	name string
	raw  *excelize.Style
}

// New creates a named style. If s is nil, the result is an empty named style:
// ExcelStyle returns nil, Append treats it as an empty base and clones the
// other style's formatting, and Registry.Resolve passes nil to excelize as the
// default style. Callers must not mutate s after passing it to New.
func New(name string, s *excelize.Style) *DefaultStyle {
	return &DefaultStyle{name: name, raw: s}
}

func (d *DefaultStyle) Name() string { return d.name }

func (d *DefaultStyle) ExcelStyle() *excelize.Style { return d.raw }

func (d *DefaultStyle) Append(other Style) Style {
	if d == nil {
		if isNilStyle(other) {
			return nil
		}

		return &DefaultStyle{name: other.Name(), raw: cloneStyle(other.ExcelStyle())}
	}
	if isNilStyle(other) {
		return &DefaultStyle{name: d.name, raw: cloneStyle(d.raw)}
	}
	merged := mergeStyles(d.raw, other.ExcelStyle())

	return &DefaultStyle{name: d.name + "+" + other.Name(), raw: merged}
}

func mergeStyles(a, b *excelize.Style) *excelize.Style {
	if a == nil {
		return cloneStyle(b)
	}
	if b == nil {
		return cloneStyle(a)
	}
	out := cloneStyle(a)
	if len(b.Border) > 0 {
		out.Border = append([]excelize.Border(nil), b.Border...)
	}
	out.Fill = mergeFill(out.Fill, b.Fill)
	out.Font = mergeFont(out.Font, b.Font)
	out.Alignment = mergeAlignment(out.Alignment, b.Alignment)
	if b.Protection != nil {
		// Protection has explicit unlock/hide semantics: false is meaningful.
		out.Protection = cloneProtection(b.Protection)
	}
	if b.NumFmt != 0 {
		out.NumFmt = b.NumFmt
	}
	if b.DecimalPlaces != nil {
		v := *b.DecimalPlaces
		out.DecimalPlaces = &v
	}
	if b.CustomNumFmt != nil {
		v := *b.CustomNumFmt
		out.CustomNumFmt = &v
	}
	if b.NegRed {
		out.NegRed = true
	}

	return out
}

func cloneStyle(s *excelize.Style) *excelize.Style {
	if s == nil {
		return nil
	}
	out := *s
	out.Border = append([]excelize.Border(nil), s.Border...)
	out.Fill.Color = append([]string(nil), s.Fill.Color...)
	out.Font = cloneFont(s.Font)
	out.Alignment = cloneAlignment(s.Alignment)
	out.Protection = cloneProtection(s.Protection)
	if s.DecimalPlaces != nil {
		v := *s.DecimalPlaces
		out.DecimalPlaces = &v
	}
	if s.CustomNumFmt != nil {
		v := *s.CustomNumFmt
		out.CustomNumFmt = &v
	}

	return &out
}

func cloneFont(f *excelize.Font) *excelize.Font {
	if f == nil {
		return nil
	}
	out := *f
	if f.ColorTheme != nil {
		v := *f.ColorTheme
		out.ColorTheme = &v
	}

	return &out
}

func cloneAlignment(a *excelize.Alignment) *excelize.Alignment {
	if a == nil {
		return nil
	}
	out := *a

	return &out
}

func cloneProtection(p *excelize.Protection) *excelize.Protection {
	if p == nil {
		return nil
	}
	out := *p

	return &out
}

func mergeFill(base, over excelize.Fill) excelize.Fill {
	out := base
	out.Color = append([]string(nil), base.Color...)
	if over.Type != "" {
		out.Type = over.Type
	}
	if over.Pattern != 0 {
		out.Pattern = over.Pattern
	}
	if len(over.Color) > 0 {
		out.Color = append([]string(nil), over.Color...)
	}
	if over.Shading != 0 {
		out.Shading = over.Shading
	}

	return out
}

// mergeFont treats Font bool/int/string zero values as "unset" so partial
// styles such as Font{Color: "#FF0000"} do not clear a base Bold/Italic/Size.
func mergeFont(base, over *excelize.Font) *excelize.Font {
	if over == nil {
		return cloneFont(base)
	}
	if base == nil {
		if isEmptyFont(over) {
			return nil
		}

		return cloneFont(over)
	}
	out := cloneFont(base)
	if over.Bold {
		out.Bold = true
	}
	if over.Italic {
		out.Italic = true
	}
	if over.Underline != "" {
		out.Underline = over.Underline
	}
	if over.Family != "" {
		out.Family = over.Family
	}
	if over.Size != 0 {
		out.Size = over.Size
	}
	if over.Strike {
		out.Strike = true
	}
	if over.Color != "" {
		out.Color = over.Color
	}
	if over.ColorIndexed != 0 {
		out.ColorIndexed = over.ColorIndexed
	}
	if over.ColorTheme != nil {
		v := *over.ColorTheme
		out.ColorTheme = &v
	}
	if over.ColorTint != 0 {
		out.ColorTint = over.ColorTint
	}
	if over.VertAlign != "" {
		out.VertAlign = over.VertAlign
	}

	return out
}

func isEmptyFont(f *excelize.Font) bool {
	return !f.Bold && !f.Italic && f.Underline == "" && f.Family == "" &&
		f.Size == 0 && !f.Strike && f.Color == "" && f.ColorIndexed == 0 &&
		f.ColorTheme == nil && f.ColorTint == 0 && f.VertAlign == ""
}

// mergeAlignment treats zero-value bool/string/int Alignment fields as "unset"
// so partial alignment styles keep base WrapText/ShrinkToFit/etc.
func mergeAlignment(base, over *excelize.Alignment) *excelize.Alignment {
	if over == nil {
		return cloneAlignment(base)
	}
	if base == nil {
		if isEmptyAlignment(over) {
			return nil
		}

		return cloneAlignment(over)
	}
	out := cloneAlignment(base)
	if over.Horizontal != "" {
		out.Horizontal = over.Horizontal
	}
	if over.Indent != 0 {
		out.Indent = over.Indent
	}
	if over.JustifyLastLine {
		out.JustifyLastLine = true
	}
	if over.ReadingOrder != 0 {
		out.ReadingOrder = over.ReadingOrder
	}
	if over.RelativeIndent != 0 {
		out.RelativeIndent = over.RelativeIndent
	}
	if over.ShrinkToFit {
		out.ShrinkToFit = true
	}
	if over.TextRotation != 0 {
		out.TextRotation = over.TextRotation
	}
	if over.Vertical != "" {
		out.Vertical = over.Vertical
	}
	if over.WrapText {
		out.WrapText = true
	}

	return out
}

func isEmptyAlignment(a *excelize.Alignment) bool {
	return a.Horizontal == "" && a.Indent == 0 && !a.JustifyLastLine &&
		a.ReadingOrder == 0 && a.RelativeIndent == 0 && !a.ShrinkToFit &&
		a.TextRotation == 0 && a.Vertical == "" && !a.WrapText
}

// Registry resolves named styles to excelize style IDs within one workbook.
type Registry struct {
	f    *excelize.File
	defs map[string]Style
	ids  map[string]styleCacheEntry
}

type styleCacheEntry struct {
	id    int
	parts []string
}

// NewRegistry creates a style registry bound to a workbook file.
func NewRegistry(f *excelize.File) *Registry {
	return &Registry{
		f:    f,
		defs: make(map[string]Style),
		ids:  make(map[string]styleCacheEntry),
	}
}

// Register adds or replaces a named style definition.
func (r *Registry) Register(s Style) error {
	if r == nil {
		return fmt.Errorf("style: nil registry")
	}
	if isNilStyle(s) || s.Name() == "" {
		return fmt.Errorf("style: invalid style")
	}
	name := s.Name()
	r.defs[name] = s
	for key, entry := range r.ids {
		if partsContain(entry.parts, name) {
			delete(r.ids, key)
		}
	}

	return nil
}

func isNilStyle(s Style) bool {
	if s == nil {
		return true
	}
	v := reflect.ValueOf(s)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func partsContain(parts []string, name string) bool {
	for _, part := range parts {
		if part == name {
			return true
		}
	}

	return false
}

// RegisterDefaults installs built-in styles used by common style tags.
func (r *Registry) RegisterDefaults() error {
	defaults := []Style{
		New("notice", &excelize.Style{
			Font:       &excelize.Font{Bold: true, Color: "#FF0000"},
			Alignment:  &excelize.Alignment{WrapText: true},
			Protection: &excelize.Protection{Locked: true},
		}),
		New("header", &excelize.Style{
			Font:       &excelize.Font{Bold: true},
			Protection: &excelize.Protection{Locked: true},
		}),
		New("header-red", &excelize.Style{
			Font:       &excelize.Font{Bold: true, Color: "#FF0000"},
			Protection: &excelize.Protection{Locked: true},
		}),
		New("body", &excelize.Style{
			NumFmt:     49,
			Protection: &excelize.Protection{Locked: false},
		}),
		New("body-blue", &excelize.Style{
			NumFmt: 49,
			Fill: excelize.Fill{
				Type:    "pattern",
				Pattern: 1,
				Color:   []string{"#DAEEF3"},
			},
			Protection: &excelize.Protection{Locked: false},
		}),
		New("locked", &excelize.Style{Protection: &excelize.Protection{Locked: true}}),
		New("unlocked", &excelize.Style{Protection: &excelize.Protection{Locked: false}}),
	}
	for _, s := range defaults {
		if err := r.Register(s); err != nil {
			return err
		}
	}

	return nil
}

// Resolve combines style parts (via Append) and returns an excelize style ID.
func (r *Registry) Resolve(parts ...string) (int, error) {
	normalized := make([]string, 0, len(parts))
	for _, part := range parts {
		if part != "" {
			normalized = append(normalized, part)
		}
	}
	if len(normalized) == 0 {
		return 0, fmt.Errorf("style: empty style list")
	}
	key := cacheKey(normalized)
	if entry, ok := r.ids[key]; ok {
		return entry.id, nil
	}
	var combined Style
	for _, part := range normalized {
		s, ok := r.defs[part]
		if !ok {
			return 0, fmt.Errorf("style: unknown %q", part)
		}
		if combined == nil {
			combined = s
		} else {
			combined = combined.Append(s)
		}
	}
	if combined == nil {
		return 0, fmt.Errorf("style: no resolvable styles in %v", parts)
	}
	id, err := r.f.NewStyle(combined.ExcelStyle())
	if err != nil {
		return 0, fmt.Errorf("style: new style: %w", err)
	}
	r.ids[key] = styleCacheEntry{id: id, parts: append([]string(nil), normalized...)}

	return id, nil
}

func cacheKey(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(strconv.Itoa(len(p)))
		b.WriteByte(':')
		b.WriteString(p)
		b.WriteByte(';')
	}

	return b.String()
}

// SplitRole splits a comma-separated style tag into role parts; each role may use + for Append.
func SplitRole(tag []string, role int) []string {
	if role >= len(tag) {
		return nil
	}
	raw := tag[role]
	if raw == "" {
		return nil
	}
	var parts []string
	for _, p := range splitPlus(raw) {
		if p != "" {
			parts = append(parts, p)
		}
	}

	return parts
}

func splitPlus(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '+' {
			out = append(out, trim(s[start:i]))
			start = i + 1
		}
	}
	out = append(out, trim(s[start:]))

	return out
}

func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t') {
		s = s[:len(s)-1]
	}

	return s
}
