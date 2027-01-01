package excelizex

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/cyclonevox/excelizex/bind"
	"github.com/cyclonevox/excelizex/convert"
	"github.com/cyclonevox/excelizex/layout"
	"github.com/cyclonevox/excelizex/schema"
	"github.com/cyclonevox/excelizex/style"
	"github.com/xuri/excelize/v2"
)

const (
	optionsSheetSuffix = "_opts"
	treeSheetSuffix    = "_tree"
	maxSheetNameLen    = 31
)

type dropdownSpec struct {
	header  string
	options []string
}

type cascadeSpec struct {
	child  string
	parent string
	tree   map[string][]string
}

type resolvedDropdown struct {
	header  string
	colIdx  int
	colName string
	options []string
}

type cascadeEntry struct {
	parentValue string
	name        string
	options     []string
	treeCol     int
}

type resolvedCascade struct {
	group        int
	child        string
	parent       string
	parentColIdx int
	childColIdx  int
	parentCol    string
	childCol     string
	entries      []cascadeEntry
}

type resolvedMerge struct {
	from string
	to   string
}

type writePlan struct {
	sc             schema.Schema
	lyt            layout.Layout
	extra          []string
	headers        []string
	headerRows     [][]any
	headerMerges   []resolvedMerge
	headerStyleIDs []int
	bodyStyleIDs   []int
	noticeStyleID  int
	noticeText     string
	exportedRows   [][]string
	dropdowns      []resolvedDropdown
	cascades       []resolvedCascade
	optionsSheet   companionPlan
	treeSheet      companionPlan
	optionsNeeded  bool
	treeNeeded     bool
}

// WriteBuilder configures and executes a typed write pipeline.
type WriteBuilder[T any] struct {
	sheet           *Sheet
	rows            []T
	templateOnly    bool
	dropdowns       []dropdownSpec
	cascades        []cascadeSpec
	extraHeaders    []string
	extraSet        bool
	streamFn        func(yield func(T) error) error
	protectPassword string
}

// Rows appends data rows to the write builder. Calling Rows again keeps earlier
// rows; Apply rebuilds the target sheet with all accumulated rows. Create a new
// builder to replace a batch instead of appending.
func (w *WriteBuilder[T]) Rows(rows ...T) *WriteBuilder[T] {
	w.rows = append(w.rows, rows...)

	return w
}

// Template marks the write as header/notice only (no data rows).
func (w *WriteBuilder[T]) Template() *WriteBuilder[T] {
	w.templateOnly = true

	return w
}

// Dropdown sets single-level validation options for a logical header name.
// Unknown headers, empty options and duplicate dropdowns are rejected before
// the target sheet is modified.
func (w *WriteBuilder[T]) Dropdown(header string, options []string) *WriteBuilder[T] {
	if header == "" {
		return w
	}
	opts := append([]string(nil), options...)
	w.dropdowns = append(w.dropdowns, dropdownSpec{header: header, options: opts})

	return w
}

// Extend sets extra column headers for a map[string]string field tagged excel:",extend"
// (named string-keyed string map types are also supported). Column order follows this
// list. Stream writes require Extend when extra columns are needed (the callback cannot
// be scanned ahead of time). Without Extend, Rows() uses a sorted union of keys found on
// the data rows. Explicit and inferred headers share validation: blank headers,
// leading/trailing whitespace, duplicates and collisions with schema columns fail
// before the target sheet is modified.
func (w *WriteBuilder[T]) Extend(headers ...string) *WriteBuilder[T] {
	w.extraHeaders = append(w.extraHeaders, headers...)
	w.extraSet = true

	return w
}

// Stream writes rows from src via excelize StreamWriter. Do not call other methods on the
// same Workbook from yield (Apply holds the workbook lock). Cannot be combined with Rows or Template.
// The source is consumed once. Without an explicit WithNotice, the first row's notice field
// supplies the notice text (full inline field path; nil inline pointers count as empty); an
// empty stream still writes headers. If the source returns an error or a row cannot be
// exported, Apply leaves the target sheet unchanged.
func (w *WriteBuilder[T]) Stream(src func(yield func(T) error) error) *WriteBuilder[T] {
	w.streamFn = src

	return w
}

// Cascade adds a dependent dropdown: child options depend on the parent cell via INDIRECT
// named ranges. Parent values must be valid Excel defined names (no spaces). Each cascade
// group gets independent stable defined names generated together with the INDIRECT formula.
// Name conflicts are checked case-insensitively within the target sheet scope (names local
// to other sheets are isolated) and against names generated in the same Apply. Only root
// columns without an explicit Dropdown receive an automatic list validation; each column
// gets one validation. Columns, options, name legality and existing-name conflicts are
// validated before the target sheet is modified.
func (w *WriteBuilder[T]) Cascade(child, parent string, tree map[string][]string) *WriteBuilder[T] {
	if child == "" || parent == "" {
		return w
	}
	cp := make(map[string][]string, len(tree))
	for k, v := range tree {
		cp[k] = append([]string(nil), v...)
	}
	w.cascades = append(w.cascades, cascadeSpec{child: child, parent: parent, tree: cp})

	return w
}

// Protect sets an optional sheet password applied on Apply.
func (w *WriteBuilder[T]) Protect(password string) *WriteBuilder[T] {
	w.protectPassword = password

	return w
}

// Apply rebuilds the sheet content (template and/or rows).
// It replaces the target sheet: previous data rows, notice text, data validations,
// and owned companion options/tree sheets from earlier Apply calls are cleared first.
// Rows appends to the builder's row list; reusing a builder across Apply calls
// writes the accumulated rows again. Create a new builder to replace a batch.
// Predictable configuration conflicts (headers, dropdown/cascade definitions,
// companion sheet ownership, defined names, styles and layouts) are rejected
// before the target sheet is modified.
func (w *WriteBuilder[T]) Apply() error {
	if w == nil {
		return fmt.Errorf("write: nil write builder")
	}
	if w.sheet == nil {
		return fmt.Errorf("write: nil sheet")
	}
	if w.sheet.wb == nil {
		return fmt.Errorf("write: nil workbook")
	}
	w.sheet.wb.mu.Lock()
	defer w.sheet.wb.mu.Unlock()
	if w.sheet.wb.f == nil {
		return fmt.Errorf("workbook: closed")
	}
	if w.streamFn != nil && len(w.rows) > 0 {
		return fmt.Errorf("write: Rows and Stream cannot be used together")
	}
	if w.streamFn != nil && w.templateOnly {
		return fmt.Errorf("write: Template and Stream cannot be used together")
	}

	plan, err := w.buildPlan()
	if err != nil {
		return err
	}
	var spool *streamSpool
	if w.streamFn != nil {
		spool, err = w.spoolStream(plan)
		if err != nil {
			return err
		}
		defer spool.close()
	}

	if err := ensureSheet(w.sheet.wb, w.sheet.name); err != nil {
		return err
	}
	if err := cleanupDefaultSheet(w.sheet.wb, w.sheet.name); err != nil {
		return err
	}
	if err := resetForApply(w.sheet.wb, w.sheet.name, plan); err != nil {
		return err
	}

	if w.streamFn != nil {
		return w.applyStream(plan, spool)
	}

	return w.applyCells(plan)
}

func (w *WriteBuilder[T]) buildPlan() (*writePlan, error) {
	sc, err := w.schemaForWrite()
	if err != nil {
		return nil, err
	}
	lyt := w.sheet.layout
	if lyt == nil {
		lyt = layout.NoticeHeaderData{}
	}
	extra, err := w.resolveExtraHeaders(sc)
	if err != nil {
		return nil, err
	}
	plan := &writePlan{
		sc:      sc,
		lyt:     lyt,
		extra:   extra,
		headers: writeHeadersList(sc, extra),
	}
	if err := validateColumnCount(len(plan.headers)); err != nil {
		return nil, fmt.Errorf("write: %w", err)
	}
	if w.streamFn == nil {
		noticeText := w.sheet.notice
		if noticeText == "" && len(w.rows) > 0 {
			noticeText, err = noticeFromRow(sc, w.rows[0])
			if err != nil {
				return nil, fmt.Errorf("write: notice: %w", err)
			}
		}
		plan.noticeText = noticeText
		if !w.templateOnly && len(w.rows) > 0 {
			plan.exportedRows = make([][]string, len(w.rows))
			for i, row := range w.rows {
				cells, err := bind.ExportRow(sc, row, extra...)
				if err != nil {
					return nil, fmt.Errorf("write: row %d: %w", i+1, err)
				}
				plan.exportedRows[i] = cells
			}
		}
	} else {
		plan.noticeText = w.sheet.notice
	}
	names := w.sheet.wb.f.GetDefinedName()
	if err := w.resolveValidationPlan(plan, names); err != nil {
		return nil, err
	}
	plan.optionsNeeded = len(plan.dropdowns) > 0
	plan.treeNeeded = len(plan.cascades) > 0
	if plan.optionsSheet, err = planCompanion(w.sheet.wb, w.sheet.name, optionsSheetSuffix, "opts", plan.optionsNeeded); err != nil {
		return nil, err
	}
	if plan.treeSheet, err = planCompanion(w.sheet.wb, w.sheet.name, treeSheetSuffix, "tree", plan.treeNeeded); err != nil {
		return nil, err
	}
	if err := prepareWriteLayout(plan); err != nil {
		return nil, err
	}
	if w.streamFn == nil {
		if err := validateCellDataRange(plan, len(plan.exportedRows)); err != nil {
			return nil, err
		}
		plan.noticeStyleID = resolveNoticeStyleID(w.sheet.wb, plan)
	}
	if plan.headerStyleIDs, err = resolveColumnStyleIDs(w.sheet.wb, sc, len(extra), 0); err != nil {
		return nil, err
	}
	if plan.bodyStyleIDs, err = resolveColumnStyleIDs(w.sheet.wb, sc, len(extra), 1); err != nil {
		return nil, err
	}

	return plan, nil
}

func prepareWriteLayout(plan *writePlan) error {
	start, end := plan.lyt.HeaderRows()
	if start < 1 || end < start || end > excelize.TotalRows {
		return fmt.Errorf("write: layout header rows %d-%d out of range", start, end)
	}
	if dataStart := plan.lyt.DataStartRow(); dataStart < 1 || dataStart > excelize.TotalRows {
		return fmt.Errorf("write: layout data start row %d out of range", dataStart)
	} else if dataStart <= end {
		return fmt.Errorf("write: layout data start row %d must follow header rows %d-%d", dataStart, start, end)
	}
	if row, ok := plan.lyt.NoticeRow(); ok {
		if row < 1 || row > excelize.TotalRows {
			return fmt.Errorf("write: layout notice row %d out of range", row)
		}
		if row >= start {
			return fmt.Errorf("write: layout notice row %d must precede header rows %d-%d", row, start, end)
		}
	}
	rows, err := plan.lyt.RenderHeaders(plan.headers)
	if err != nil {
		return fmt.Errorf("write: render headers: %w", err)
	}
	wantRows := end - start + 1
	if len(rows) != wantRows {
		return fmt.Errorf("write: layout rendered %d header rows, HeaderRows expects %d", len(rows), wantRows)
	}
	for i, row := range rows {
		if err := validateColumnCount(len(row)); err != nil {
			return fmt.Errorf("write: header row %d: %w", start+i, err)
		}
	}
	plan.headerRows = rows
	if m, ok := plan.lyt.(layout.Merger); ok {
		for _, mg := range m.HeaderMerges(start, len(plan.headers)) {
			if mg.Row < start || mg.Row > end {
				return fmt.Errorf("write: merge row %d outside header rows %d-%d", mg.Row, start, end)
			}
			if mg.From < 0 || mg.To < mg.From || mg.To >= len(plan.headers) {
				return fmt.Errorf("write: merge columns %d-%d out of range for %d header columns", mg.From, mg.To, len(plan.headers))
			}
			from, err := excelize.CoordinatesToCellName(mg.From+1, mg.Row)
			if err != nil {
				return fmt.Errorf("write: merge: %w", err)
			}
			to, err := excelize.CoordinatesToCellName(mg.To+1, mg.Row)
			if err != nil {
				return fmt.Errorf("write: merge: %w", err)
			}
			plan.headerMerges = append(plan.headerMerges, resolvedMerge{from: from, to: to})
		}
	}

	return nil
}

func validateCellDataRange(plan *writePlan, dataRows int) error {
	dataStart := plan.lyt.DataStartRow()
	if dataRows > 0 {
		if err := validateDataRowCount(dataStart, dataRows); err != nil {
			return err
		}

		return nil
	}
	if hasColumnStyle(plan.sc, 1) && dataStart+999 > excelize.TotalRows {
		return fmt.Errorf("write: body style range from row %d exceeds sheet row limit", dataStart)
	}

	return nil
}

func validateDataRowCount(dataStart, dataRows int) error {
	if dataRows > 0 && dataStart+dataRows-1 > excelize.TotalRows {
		return fmt.Errorf("write: %d data rows starting at row %d exceed sheet row limit", dataRows, dataStart)
	}

	return nil
}

func hasColumnStyle(sc schema.Schema, role int) bool {
	for _, col := range sc.Columns {
		if len(style.SplitRole(col.Style, role)) > 0 {
			return true
		}
	}

	return false
}

func resolveColumnStyleIDs(wb *Workbook, sc schema.Schema, extra, role int) ([]int, error) {
	ids := make([]int, len(sc.Columns)+extra)
	if wb.styles == nil {
		return ids, nil
	}
	roleName := "header"
	if role > 0 {
		roleName = "body"
	}
	for i, col := range sc.Columns {
		parts := style.SplitRole(col.Style, role)
		if len(parts) == 0 {
			continue
		}
		id, err := wb.styles.Resolve(parts...)
		if err != nil {
			return nil, fmt.Errorf("write: %s style: %w", roleName, err)
		}
		ids[i] = id
	}

	return ids, nil
}

func resolveNoticeStyleID(wb *Workbook, plan *writePlan) int {
	if wb.styles == nil {
		return 0
	}
	if _, ok := plan.lyt.NoticeRow(); !ok || plan.noticeText == "" {
		return 0
	}
	if id, err := wb.styles.Resolve("notice"); err == nil {
		return id
	}

	return 0
}

func (w *WriteBuilder[T]) applyCells(plan *writePlan) error {
	wb := w.sheet.wb
	sheet := w.sheet.name
	if err := writeNotice(wb, sheet, plan.lyt, plan.noticeText, plan.noticeStyleID); err != nil {
		return err
	}
	if err := writeHeaders(wb, sheet, plan.lyt, plan.headerRows); err != nil {
		return err
	}
	if err := applyHeaderMerges(wb, sheet, plan.headerMerges, nil); err != nil {
		return err
	}

	dataCount := 0
	if !w.templateOnly && len(plan.exportedRows) > 0 {
		dataStart := plan.lyt.DataStartRow()
		for i, rowCells := range plan.exportedRows {
			addr, err := excelize.JoinCellName("A", dataStart+i)
			if err != nil {
				return err
			}
			cells := rowCells
			if err := wb.f.SetSheetRow(sheet, addr, &cells); err != nil {
				return fmt.Errorf("write: set row: %w", err)
			}
		}
		dataCount = len(plan.exportedRows)
	}

	if err := applyStyles(wb, sheet, plan, dataCount); err != nil {
		return err
	}
	if err := applyDropdowns(wb, sheet, plan.lyt, plan.dropdowns); err != nil {
		return err
	}
	if err := applyCascades(wb, sheet, plan.lyt, plan.cascades); err != nil {
		return err
	}
	if w.protectPassword != "" {
		if err := protectSheet(wb.f, sheet, w.protectPassword); err != nil {
			return fmt.Errorf("write: protect sheet: %w", err)
		}
	}

	return nil
}

func (w *WriteBuilder[T]) schemaForWrite() (schema.Schema, error) {
	if w.sheet.schema != nil {
		sc := *w.sheet.schema
		if err := validateExplicitSchema(sc); err != nil {
			return schema.Schema{}, err
		}

		return sc, nil
	}
	var zero T

	return schema.New(zero)
}

func validateExplicitSchema(sc schema.Schema) error {
	if len(sc.Columns) == 0 {
		return fmt.Errorf("write: schema: empty schema with no columns")
	}
	if err := validateColumnCount(len(sc.Columns)); err != nil {
		return fmt.Errorf("write: schema: %w", err)
	}
	if err := sc.Validate(); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	for _, col := range sc.Columns {
		if strings.TrimSpace(col.Header) != col.Header {
			return fmt.Errorf("write: schema: column header %q has leading or trailing whitespace", col.Header)
		}
	}

	return nil
}

func validateColumnCount(n int) error {
	if n > excelize.MaxColumns {
		return fmt.Errorf("%d columns exceed sheet column limit %d", n, excelize.MaxColumns)
	}

	return nil
}

func ensureSheet(wb *Workbook, name string) error {
	idx, err := wb.f.GetSheetIndex(name)
	if err != nil {
		return fmt.Errorf("write: sheet index: %w", err)
	}
	if idx != -1 {
		return nil
	}
	if _, err := wb.f.NewSheet(name); err != nil {
		return fmt.Errorf("write: new sheet: %w", err)
	}

	return nil
}

// cleanupDefaultSheet removes excelize's blank Sheet1 only for workbooks created
// by New(), and only when Sheet1 is still empty. Open() workbooks never auto-delete.
func cleanupDefaultSheet(wb *Workbook, name string) error {
	if !wb.createdNew || name == "Sheet1" {
		return nil
	}
	idx, err := wb.f.GetSheetIndex("Sheet1")
	if err != nil {
		return err
	}
	if idx == -1 {
		return nil
	}
	rows, err := wb.f.GetRows("Sheet1")
	if err != nil {
		return err
	}
	if !sheetRowsEmpty(rows) {
		return nil
	}

	return wb.f.DeleteSheet("Sheet1")
}

func resetForApply(wb *Workbook, sheet string, plan *writePlan) error {
	_ = wb.f.UnprotectSheet(sheet)
	if err := wb.f.DeleteDataValidation(sheet); err != nil {
		return fmt.Errorf("write: clear validations: %w", err)
	}
	if err := clearSheetRows(wb, sheet); err != nil {
		return err
	}
	if err := deleteOwnedCascadeNames(wb, sheet); err != nil {
		return err
	}
	if err := reconcileCompanion(wb, sheet, &plan.optionsSheet, plan.optionsNeeded); err != nil {
		return err
	}
	if err := reconcileCompanion(wb, sheet, &plan.treeSheet, plan.treeNeeded); err != nil {
		return err
	}

	return nil
}

func deleteOwnedCascadeNames(wb *Workbook, target string) error {
	for _, dn := range wb.f.GetDefinedName() {
		if !isOwnedCascadeName(dn, target) {
			continue
		}
		if err := wb.f.DeleteDefinedName(&excelize.DefinedName{Name: dn.Name, Scope: dn.Scope}); err != nil {
			return fmt.Errorf("write: delete defined name %q: %w", dn.Name, err)
		}
	}

	return nil
}

func reconcileCompanion(wb *Workbook, target string, p *companionPlan, needed bool) error {
	if !needed {
		if p.owned && p.exists {
			if err := wb.f.DeleteSheet(p.sheet); err != nil {
				return fmt.Errorf("write: delete companion sheet %q: %w", p.sheet, err)
			}
		}

		return nil
	}
	if !p.exists {
		if _, err := wb.f.NewSheet(p.sheet); err != nil {
			return fmt.Errorf("write: companion sheet %q: %w", p.sheet, err)
		}
	} else if err := clearSheetRows(wb, p.sheet); err != nil {
		return err
	}
	codeName := sheetCodeName(p.kind, target)
	if err := wb.f.SetSheetProps(p.sheet, &excelize.SheetPropsOptions{CodeName: &codeName}); err != nil {
		return fmt.Errorf("write: companion sheet owner: %w", err)
	}
	p.owned = true

	return nil
}

func clearSheetRows(wb *Workbook, sheet string) error {
	rows, err := wb.f.GetRows(sheet)
	if err != nil {
		return fmt.Errorf("write: get rows: %w", err)
	}
	for row := len(rows); row >= 1; row-- {
		if err := wb.f.RemoveRow(sheet, row); err != nil {
			return fmt.Errorf("write: clear row %d: %w", row, err)
		}
	}

	return nil
}

func sheetRowsEmpty(rows [][]string) bool {
	for _, row := range rows {
		for _, c := range row {
			if strings.TrimSpace(c) != "" {
				return false
			}
		}
	}

	return true
}

func optionsSheetName(sheet string) string {
	return companionSheetName(sheet, optionsSheetSuffix)
}

func treeSheetName(sheet string) string {
	return companionSheetName(sheet, treeSheetSuffix)
}

func companionSheetName(sheet, suffix string) string {
	suffixRunes := utf8.RuneCountInString(suffix)
	maxBase := maxSheetNameLen - suffixRunes
	if maxBase < 1 {
		maxBase = 1
	}
	runes := []rune(sheet)
	if len(runes) > maxBase {
		runes = runes[:maxBase]
	}

	return string(runes) + suffix
}

func quoteSheetForFormula(name string) string {
	return "'" + strings.ReplaceAll(name, "'", "''") + "'"
}

func escapeFormulaXML(formula string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(formula)
}

func noticeFromRow[T any](sc schema.Schema, row T) (string, error) {
	if sc.Notice == "" {
		return "", nil
	}
	f, found, err := bind.LookupFieldReadOnly(row, sc.Notice)
	if err != nil {
		return "", err
	}
	if !found {
		return "", nil
	}

	return convert.From(f, "")
}

func writeNotice(wb *Workbook, sheet string, lyt layout.Layout, text string, styleID int) error {
	row, ok := lyt.NoticeRow()
	if !ok || text == "" {
		return nil
	}
	addr, err := excelize.JoinCellName("A", row)
	if err != nil {
		return err
	}
	if err := wb.f.SetCellStr(sheet, addr, text); err != nil {
		return fmt.Errorf("write: notice: %w", err)
	}
	if styleID != 0 {
		if err := wb.f.SetCellStyle(sheet, addr, addr, styleID); err != nil {
			return fmt.Errorf("write: notice style: %w", err)
		}
	}

	return nil
}

func writeHeaders(wb *Workbook, sheet string, lyt layout.Layout, headerRows [][]any) error {
	start, _ := lyt.HeaderRows()
	for i, row := range headerRows {
		addr, err := excelize.JoinCellName("A", start+i)
		if err != nil {
			return err
		}
		cells := append([]any(nil), row...)
		if err := wb.f.SetSheetRow(sheet, addr, &cells); err != nil {
			return fmt.Errorf("write: header: %w", err)
		}
	}

	return nil
}

func applyStyles(wb *Workbook, sheet string, plan *writePlan, dataRows int) error {
	if wb.styles == nil {
		return nil
	}
	headerStart, headerEnd := plan.lyt.HeaderRows()
	dataStart := plan.lyt.DataStartRow()
	endDataRow := dataStart + dataRows - 1
	if dataRows == 0 {
		endDataRow = dataStart + 999
	}
	for i, col := range plan.sc.Columns {
		colName, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			return err
		}
		if len(style.SplitRole(col.Style, 0)) > 0 {
			id := plan.headerStyleIDs[i]
			top := colName + strconv.Itoa(headerStart)
			bottom := colName + strconv.Itoa(headerEnd)
			if err := wb.f.SetCellStyle(sheet, top, bottom, id); err != nil {
				return fmt.Errorf("write: set header style: %w", err)
			}
		}
		if len(style.SplitRole(col.Style, 1)) > 0 {
			id := plan.bodyStyleIDs[i]
			top := colName + strconv.Itoa(dataStart)
			bottom := colName + strconv.Itoa(endDataRow)
			if err := wb.f.SetCellStyle(sheet, top, bottom, id); err != nil {
				return fmt.Errorf("write: set body style: %w", err)
			}
		}
	}

	return nil
}

func applyDropdowns(wb *Workbook, sheet string, lyt layout.Layout, specs []resolvedDropdown) error {
	if len(specs) == 0 {
		return nil
	}
	optionsSheet := optionsSheetName(sheet)
	dataStart := lyt.DataStartRow()
	for i, spec := range specs {
		rowVals := make([]any, len(spec.options))
		for j, o := range spec.options {
			rowVals[j] = o
		}
		optAddr, err := excelize.JoinCellName("A", i+1)
		if err != nil {
			return err
		}
		if err := wb.f.SetSheetRow(optionsSheet, optAddr, &rowVals); err != nil {
			return fmt.Errorf("write: dropdown options: %w", err)
		}
		endCol, err := excelize.ColumnNumberToName(len(spec.options))
		if err != nil {
			return err
		}
		formula := fmt.Sprintf("%s!$A$%d:$%s$%d", quoteSheetForFormula(optionsSheet), i+1, endCol, i+1)
		formula = escapeFormulaXML(formula)
		dv := excelize.NewDataValidation(true)
		dv.Sqref = fmt.Sprintf("%s%d:%s1048576", spec.colName, dataStart, spec.colName)
		dv.SetSqrefDropList(formula)
		dv.ShowInputMessage = true
		dv.ShowErrorMessage = true
		msg := "请按下拉框中的文本进行正确填写"
		dv.Error = &msg
		if err := wb.f.AddDataValidation(sheet, dv); err != nil {
			return fmt.Errorf("write: add validation: %w", err)
		}
	}
	if err := wb.f.SetSheetVisible(optionsSheet, false); err != nil {
		return fmt.Errorf("write: hide options sheet: %w", err)
	}

	return nil
}

func columnIndex(headers []string, header string) int {
	for i, h := range headers {
		if h == header {
			return i
		}
	}

	return -1
}

func writeHeadersList(sc schema.Schema, extra []string) []string {
	headers := make([]string, 0, len(sc.Columns)+len(extra))
	for _, c := range sc.Columns {
		headers = append(headers, c.Header)
	}

	return append(headers, extra...)
}

func (w *WriteBuilder[T]) resolveExtraHeaders(sc schema.Schema) ([]string, error) {
	if w.extraSet {
		if sc.ExtendField == "" && len(w.extraHeaders) > 0 {
			return nil, fmt.Errorf("write: Extend used but type has no excel:\",extend\" map")
		}
		if err := validateExtraHeaders(sc, w.extraHeaders); err != nil {
			return nil, err
		}

		return append([]string(nil), w.extraHeaders...), nil
	}
	if sc.ExtendField == "" || w.streamFn != nil || w.templateOnly {
		return nil, nil
	}

	return collectExtendHeaders(sc, w.rows)
}

func (w *WriteBuilder[T]) resolveValidationPlan(plan *writePlan, names []excelize.DefinedName) error {
	childSet := make(map[string]struct{}, len(w.cascades))
	treeCols := 0
	for _, c := range w.cascades {
		if c.child == "" || c.parent == "" {
			return fmt.Errorf("write: cascade: empty header")
		}
		if c.child == c.parent {
			return fmt.Errorf("write: cascade: child and parent are both %q", c.child)
		}
		if _, dup := childSet[c.child]; dup {
			return fmt.Errorf("write: cascade: duplicate child header %q", c.child)
		}
		childSet[c.child] = struct{}{}
		if len(c.tree) == 0 {
			return fmt.Errorf("write: cascade %q: empty tree", c.child)
		}
		if treeCols+len(c.tree) > excelize.MaxColumns {
			return fmt.Errorf("write: cascade %q: %d tree columns exceed sheet column limit %d", c.child, treeCols+len(c.tree), excelize.MaxColumns)
		}
		treeCols += len(c.tree)
	}
	explicit := make(map[string]struct{}, len(w.dropdowns))
	for _, d := range w.dropdowns {
		if _, isChild := childSet[d.header]; isChild {
			return fmt.Errorf("write: cascade child %q cannot also have Dropdown", d.header)
		}
		if _, dup := explicit[d.header]; dup {
			return fmt.Errorf("write: duplicate dropdown for header %q", d.header)
		}
		colIdx := columnIndex(plan.headers, d.header)
		if colIdx < 0 {
			return fmt.Errorf("write: dropdown: unknown header %q", d.header)
		}
		if len(d.options) == 0 {
			return fmt.Errorf("write: dropdown %q: empty options", d.header)
		}
		if len(d.options) > excelize.MaxColumns {
			return fmt.Errorf("write: dropdown %q: %d options exceed sheet column limit %d", d.header, len(d.options), excelize.MaxColumns)
		}
		colName, err := excelize.ColumnNumberToName(colIdx + 1)
		if err != nil {
			return err
		}
		explicit[d.header] = struct{}{}
		plan.dropdowns = append(plan.dropdowns, resolvedDropdown{
			header:  d.header,
			colIdx:  colIdx,
			colName: colName,
			options: append([]string(nil), d.options...),
		})
	}

	batchNames := make(map[string]string)
	for gi, c := range w.cascades {
		parentIdx := columnIndex(plan.headers, c.parent)
		if parentIdx < 0 {
			return fmt.Errorf("write: cascade: unknown parent header %q", c.parent)
		}
		childIdx := columnIndex(plan.headers, c.child)
		if childIdx < 0 {
			return fmt.Errorf("write: cascade: unknown child header %q", c.child)
		}
		parentCol, err := excelize.ColumnNumberToName(parentIdx + 1)
		if err != nil {
			return err
		}
		childCol, err := excelize.ColumnNumberToName(childIdx + 1)
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(c.tree))
		for k := range c.tree {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		rc := resolvedCascade{
			group:        gi,
			child:        c.child,
			parent:       c.parent,
			parentColIdx: parentIdx,
			childColIdx:  childIdx,
			parentCol:    parentCol,
			childCol:     childCol,
		}
		for _, parentVal := range keys {
			if parentVal == "" {
				return fmt.Errorf("write: cascade %q: empty parent value", c.parent)
			}
			if !isValidDefinedName(parentVal) {
				return fmt.Errorf("write: cascade %q: invalid parent value %q (must be a valid Excel defined name)", c.parent, parentVal)
			}
			children := c.tree[parentVal]
			if len(children) == 0 {
				return fmt.Errorf("write: cascade %q: no options for %q", c.child, parentVal)
			}
			if len(children) > excelize.TotalRows {
				return fmt.Errorf("write: cascade %q: %d options for %q exceed sheet row limit %d", c.child, len(children), parentVal, excelize.TotalRows)
			}
			for _, child := range children {
				if strings.TrimSpace(child) == "" {
					return fmt.Errorf("write: cascade %q: empty option for %q", c.child, parentVal)
				}
			}
			name := cascadeNameFor(gi, parentVal)
			if !isValidDefinedName(name) {
				return fmt.Errorf("write: cascade %q: generated defined name %q is invalid", c.child, name)
			}
			if err := checkCascadeNameConflict(names, name, w.sheet.name, batchNames); err != nil {
				return err
			}
			rc.entries = append(rc.entries, cascadeEntry{
				parentValue: parentVal,
				name:        name,
				options:     append([]string(nil), children...),
			})
		}
		plan.cascades = append(plan.cascades, rc)
	}
	treeCol := 1
	for i := range plan.cascades {
		for j := range plan.cascades[i].entries {
			plan.cascades[i].entries[j].treeCol = treeCol
			treeCol++
		}
	}
	for _, c := range w.cascades {
		if _, isChild := childSet[c.parent]; isChild {
			continue
		}
		if _, ok := explicit[c.parent]; ok {
			continue
		}
		already := false
		for _, d := range plan.dropdowns {
			if d.header == c.parent {
				already = true
				break
			}
		}
		if already {
			continue
		}
		colIdx := columnIndex(plan.headers, c.parent)
		colName, err := excelize.ColumnNumberToName(colIdx + 1)
		if err != nil {
			return err
		}
		keys := make([]string, 0, len(c.tree))
		for k := range c.tree {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		explicit[c.parent] = struct{}{}
		plan.dropdowns = append(plan.dropdowns, resolvedDropdown{
			header:  c.parent,
			colIdx:  colIdx,
			colName: colName,
			options: keys,
		})
	}

	return nil
}

func validateExtraHeaders(sc schema.Schema, extra []string) error {
	seen := make(map[string]struct{}, len(extra))
	for _, h := range extra {
		if strings.TrimSpace(h) == "" {
			return fmt.Errorf("write: empty extend header")
		}
		if strings.TrimSpace(h) != h {
			return fmt.Errorf("write: extend header %q has leading or trailing whitespace", h)
		}
		if _, ok := sc.ColumnByHeader(h); ok {
			return fmt.Errorf("write: extend header %q collides with schema column", h)
		}
		if _, dup := seen[h]; dup {
			return fmt.Errorf("write: duplicate extend header %q", h)
		}
		seen[h] = struct{}{}
	}

	return nil
}

func collectExtendHeaders[T any](sc schema.Schema, rows []T) ([]string, error) {
	seen := make(map[string]struct{})
	var out []string
	for _, row := range rows {
		m, err := bind.ExtendMap(sc, row)
		if err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
			out = append(out, k)
		}
	}
	if err := validateExtraHeaders(sc, out); err != nil {
		return nil, err
	}

	return out, nil
}

func applyHeaderMerges(wb *Workbook, sheet string, merges []resolvedMerge, sw *excelize.StreamWriter) error {
	for _, mg := range merges {
		if sw != nil {
			if err := sw.MergeCell(mg.from, mg.to); err != nil {
				return fmt.Errorf("write: merge: %w", err)
			}

			continue
		}
		if err := wb.f.MergeCell(sheet, mg.from, mg.to); err != nil {
			return fmt.Errorf("write: merge: %w", err)
		}
	}

	return nil
}

func protectSheet(f *excelize.File, sheet, password string) error {
	return f.ProtectSheet(sheet, &excelize.SheetProtectionOptions{
		Password:            password,
		EditObjects:         true,
		EditScenarios:       true,
		SelectLockedCells:   true,
		SelectUnlockedCells: true,
	})
}
