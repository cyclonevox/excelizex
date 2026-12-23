package excelizex

import (
	"fmt"
	"strings"

	"github.com/cyclonevox/excelizex/layout"
	"github.com/xuri/excelize/v2"
)

func applyCascades(wb *Workbook, sheet string, lyt layout.Layout, specs []resolvedCascade) error {
	if len(specs) == 0 {
		return nil
	}
	treeSheet := treeSheetName(sheet)
	dataStart := lyt.DataStartRow()
	for _, spec := range specs {
		for _, entry := range spec.entries {
			treeColName, err := excelize.ColumnNumberToName(entry.treeCol)
			if err != nil {
				return err
			}
			for i, child := range entry.options {
				cell, err := excelize.JoinCellName(treeColName, i+1)
				if err != nil {
					return err
				}
				if err := wb.f.SetCellStr(treeSheet, cell, child); err != nil {
					return fmt.Errorf("write: cascade options: %w", err)
				}
			}
			refers := fmt.Sprintf("%s!$%s$1:$%s$%d", quoteSheetForFormula(treeSheet), treeColName, treeColName, len(entry.options))
			meta := ownerMeta{
				Kind:   "cascade",
				Target: sheet,
				Group:  spec.group,
				Parent: entry.parentValue,
				Child:  spec.child,
				Name:   entry.name,
			}
			if err := wb.f.SetDefinedName(&excelize.DefinedName{
				Name:     entry.name,
				RefersTo: refers,
				Scope:    sheet,
				Comment:  encodeOwnerMeta(meta),
			}); err != nil {
				return fmt.Errorf("write: cascade defined name %q: %w", entry.name, err)
			}
		}
		formula := fmt.Sprintf("INDIRECT(\"%s\"&$%s%d)", cascadeNamePrefixFor(spec.group), spec.parentCol, dataStart)
		formula = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(formula)
		dv := excelize.NewDataValidation(true)
		dv.Sqref = fmt.Sprintf("%s%d:%s1048576", spec.childCol, dataStart, spec.childCol)
		dv.SetSqrefDropList(formula)
		dv.ShowInputMessage = true
		dv.ShowErrorMessage = true
		msg := "请先选择上级下拉，再选择本列"
		dv.Error = &msg
		if err := wb.f.AddDataValidation(sheet, dv); err != nil {
			return fmt.Errorf("write: cascade validation: %w", err)
		}
	}
	if err := wb.f.SetSheetVisible(treeSheet, false); err != nil {
		return fmt.Errorf("write: hide tree sheet: %w", err)
	}

	return nil
}
