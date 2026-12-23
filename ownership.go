package excelizex

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const ownerCommentPrefix = "excelizex:v1:"

type ownerMeta struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
	Group  int    `json:"group,omitempty"`
	Parent string `json:"parent,omitempty"`
	Child  string `json:"child,omitempty"`
	Name   string `json:"name,omitempty"`
}

func encodeOwnerMeta(m ownerMeta) string {
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}

	return ownerCommentPrefix + string(b)
}

func parseOwnerMeta(comment string) (ownerMeta, bool) {
	if !strings.HasPrefix(comment, ownerCommentPrefix) {
		return ownerMeta{}, false
	}
	var m ownerMeta
	if err := json.Unmarshal([]byte(strings.TrimPrefix(comment, ownerCommentPrefix)), &m); err != nil {
		return ownerMeta{}, false
	}
	if m.Kind == "" || m.Target == "" {
		return ownerMeta{}, false
	}

	return m, true
}

// sheetCodeName returns a short Office-legal worksheet codeName that binds the
// companion sheet to its kind and full target sheet name via a stable digest.
// Office worksheet codeName values are limited to 31 characters and may not
// contain characters such as ":".
func sheetCodeName(kind, target string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + target))
	label := "Opts"
	if kind == "tree" {
		label = "Tree"
	}

	return "xlz" + label + hex.EncodeToString(sum[:10])
}

type companionPlan struct {
	kind   string
	sheet  string
	needed bool
	exists bool
	owned  bool
}

func planCompanion(wb *Workbook, target, suffix, kind string, needed bool) (companionPlan, error) {
	sheet := companionSheetName(target, suffix)
	p := companionPlan{
		kind:   kind,
		sheet:  sheet,
		needed: needed,
	}
	if sheet == target {
		if needed {
			return p, fmt.Errorf("write: companion sheet name %q collides with target sheet", sheet)
		}
		return p, nil
	}
	idx, err := wb.f.GetSheetIndex(sheet)
	if err != nil {
		return p, fmt.Errorf("write: companion sheet index: %w", err)
	}
	p.exists = idx != -1
	if p.exists {
		props, err := wb.f.GetSheetProps(sheet)
		if err != nil {
			return p, fmt.Errorf("write: companion sheet props: %w", err)
		}
		if props.CodeName != nil {
			if *props.CodeName == sheetCodeName(kind, target) {
				p.owned = true
			}
		}
	}
	if needed && p.exists && !p.owned {
		return p, fmt.Errorf("write: sheet %q already exists and is not owned by excelizex for sheet %q", sheet, target)
	}

	return p, nil
}

func isOwnedCascadeName(dn excelize.DefinedName, target string) bool {
	if dn.Scope != target {
		return false
	}
	meta, ok := parseOwnerMeta(dn.Comment)
	if !ok || meta.Kind != "cascade" || meta.Target != target {
		return false
	}
	if meta.Name == "" || meta.Name != dn.Name || meta.Child == "" {
		return false
	}
	if dn.Name != cascadeNameFor(meta.Group, meta.Parent) {
		return false
	}

	return strings.Contains(dn.RefersTo, quoteSheetForFormula(treeSheetName(target))+"!")
}

func checkCascadeNameConflict(names []excelize.DefinedName, name, target string, batch map[string]string) error {
	lower := strings.ToLower(name)
	if prev, ok := batch[lower]; ok {
		return fmt.Errorf("write: cascade defined names %q and %q differ only by case", prev, name)
	}
	for _, dn := range names {
		if !strings.EqualFold(dn.Name, name) {
			continue
		}
		scope := dn.Scope
		if scope == "" {
			scope = "Workbook"
		}
		if scope != target && scope != "Workbook" {
			continue
		}
		// Any name owned by this target sheet is cleaned up before re-creation.
		if isOwnedCascadeName(dn, target) {
			continue
		}

		return fmt.Errorf("write: cascade defined name %q conflicts with existing defined name %q in scope %q", name, dn.Name, scope)
	}
	batch[lower] = name

	return nil
}

const cascadeNamePrefix = "excelizex_c"

func cascadeNameFor(group int, parentValue string) string {
	return fmt.Sprintf("%s%d_%s", cascadeNamePrefix, group+1, parentValue)
}

func cascadeNamePrefixFor(group int) string {
	return fmt.Sprintf("%s%d_", cascadeNamePrefix, group+1)
}

func isValidDefinedName(name string) bool {
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !isDefinedNameStart(r) {
				return false
			}
			continue
		}
		if !isDefinedNamePart(r) {
			return false
		}
	}
	if looksLikeCellRef(name) || looksLikeR1C1(name) {
		return false
	}

	return true
}

func isDefinedNameStart(r rune) bool {
	return r == '_' || r == '\\' || unicode.IsLetter(r)
}

func isDefinedNamePart(r rune) bool {
	return isDefinedNameStart(r) || unicode.IsDigit(r) || r == '.'
}

func looksLikeCellRef(s string) bool {
	i, letters := 0, 0
	for i < len(s) && ((s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= 'a' && s[i] <= 'z')) {
		i++
		letters++
	}
	if letters == 0 || letters > 3 || i == len(s) {
		return false
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}

	return true
}

func looksLikeR1C1(s string) bool {
	if len(s) < 2 {
		return false
	}
	i := 0
	if s[i] != 'R' && s[i] != 'r' {
		return false
	}
	i++
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i >= len(s) || (s[i] != 'C' && s[i] != 'c') {
		return false
	}
	i++
	for i < len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		i++
	}

	return true
}
