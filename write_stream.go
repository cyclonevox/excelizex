package excelizex

import (
	"bufio"
	"encoding/gob"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"reflect"
	"unsafe"

	"github.com/cyclonevox/excelizex/bind"
	"github.com/xuri/excelize/v2"
)

type streamSpool struct {
	file *os.File
	rows int
}

func (s *streamSpool) close() {
	if s == nil || s.file == nil {
		return
	}
	name := s.file.Name()
	_ = s.file.Close()
	_ = os.Remove(name)
	s.file = nil
}

func (s *streamSpool) rewind() error {
	_, err := s.file.Seek(0, io.SeekStart)

	return err
}

// spoolStream consumes the source before the workbook is touched so that a
// source or export error leaves the original sheet intact. Rows are serialized
// to a temporary file to keep memory bounded during large stream writes.
func (w *WriteBuilder[T]) spoolStream(plan *writePlan) (*streamSpool, error) {
	f, err := os.CreateTemp("", "excelizex-stream-*")
	if err != nil {
		return nil, fmt.Errorf("write: stream spool: %w", err)
	}
	spool := &streamSpool{file: f}
	success := false
	defer func() {
		if !success {
			spool.close()
		}
	}()
	bw := bufio.NewWriter(f)
	enc := gob.NewEncoder(bw)
	noticeText := plan.noticeText
	n := 0
	var yieldErr error
	err = w.streamFn(func(row T) error {
		if yieldErr != nil {
			return yieldErr
		}
		if n == 0 && noticeText == "" {
			text, err := noticeFromRow(plan.sc, row)
			if err != nil {
				yieldErr = fmt.Errorf("write: notice: %w", err)

				return yieldErr
			}
			noticeText = text
		}
		cells, err := bind.ExportRow(plan.sc, row, plan.extra...)
		if err != nil {
			yieldErr = err

			return err
		}
		if err := enc.Encode(cells); err != nil {
			yieldErr = fmt.Errorf("write: stream spool: %w", err)

			return yieldErr
		}
		n++

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("write: stream: %w", err)
	}
	if yieldErr != nil {
		return nil, fmt.Errorf("write: stream: %w", yieldErr)
	}
	if err := bw.Flush(); err != nil {
		return nil, fmt.Errorf("write: stream spool: %w", err)
	}
	if err := validateDataRowCount(plan.lyt.DataStartRow(), n); err != nil {
		return nil, err
	}
	plan.noticeText = noticeText
	plan.noticeStyleID = resolveNoticeStyleID(w.sheet.wb, plan)
	spool.rows = n
	success = true

	return spool, nil
}

func (w *WriteBuilder[T]) applyStream(plan *writePlan, spool *streamSpool) error {
	sheet := w.sheet.name
	lyt := plan.lyt
	f := w.sheet.wb.f
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return fmt.Errorf("write: stream writer: %w", err)
	}
	finalized := false
	defer func() {
		if !finalized {
			discardStreamWriter(f, sw)
		}
	}()
	headerIDs := plan.headerStyleIDs
	bodyIDs := plan.bodyStyleIDs
	noticeID := plan.noticeStyleID

	start, _ := lyt.HeaderRows()
	headerRows := plan.headerRows
	noticeText := plan.noticeText
	if row, ok := lyt.NoticeRow(); ok && noticeText != "" {
		if err := streamSetRow(sw, row, []string{noticeText}, []int{noticeID}); err != nil {
			return fmt.Errorf("write: notice: %w", err)
		}
	}
	for i, row := range headerRows {
		if err := streamSetRow(sw, start+i, anyRowToStrings(row), headerIDs); err != nil {
			return fmt.Errorf("write: header: %w", err)
		}
	}
	if err := applyHeaderMerges(w.sheet.wb, sheet, plan.headerMerges, sw); err != nil {
		return err
	}
	if err := spool.rewind(); err != nil {
		return fmt.Errorf("write: stream spool: %w", err)
	}
	dec := gob.NewDecoder(bufio.NewReader(spool.file))
	dataStart := lyt.DataStartRow()
	for i := 0; i < spool.rows; i++ {
		var cells []string
		if err := dec.Decode(&cells); err != nil {
			return fmt.Errorf("write: stream spool: %w", err)
		}
		if err := streamSetRow(sw, dataStart+i, cells, bodyIDs); err != nil {
			return fmt.Errorf("write: stream: %w", err)
		}
	}

	if err := applyDropdowns(w.sheet.wb, sheet, lyt, plan.dropdowns); err != nil {
		return err
	}
	if err := applyCascades(w.sheet.wb, sheet, lyt, plan.cascades); err != nil {
		return err
	}
	if w.protectPassword != "" {
		if err := protectSheet(w.sheet.wb.f, sheet, w.protectPassword); err != nil {
			return fmt.Errorf("write: protect sheet: %w", err)
		}
	}
	if err := sw.Flush(); err != nil {
		return fmt.Errorf("write: stream flush: %w", err)
	}
	path, data, err := detachStreamWriter(f, sw)
	if err != nil {
		return err
	}
	f.Pkg.Store(path, data)
	finalized = true

	return nil
}

// detachStreamWriter removes sw from excelize's internal streams map and reads
// the finalized worksheet XML. excelize v2.9.0 keeps flushed StreamWriters in
// File.streams: Save writes those raw streams directly and skips same-path Pkg
// entries, so later normal writes or WriteErrors on the sheet would be dropped
// unless the stream is moved into Pkg. Flush also never closes the rawData temp
// file, so detaching releases it here instead of leaking on repeated stream
// writes.
func detachStreamWriter(f *excelize.File, sw *excelize.StreamWriter) (string, []byte, error) {
	streams, err := excelizeStreams(f)
	if err != nil {
		return "", nil, err
	}
	path := ""
	for p, candidate := range streams {
		if candidate == sw {
			path = p

			break
		}
	}
	if path == "" {
		return "", nil, fmt.Errorf("write: stream writer for sheet %q is not attached", sw.Sheet)
	}
	data, readErr := readStreamXML(sw)
	delete(streams, path)
	if readErr != nil {
		ensureValidWorksheet(f, sw.Sheet, path)

		return "", nil, fmt.Errorf("write: stream XML: %w", readErr)
	}

	return path, data, nil
}

// discardStreamWriter drops a failed StreamWriter without serializing partial
// row XML, ensuring the workbook still saves a well-formed worksheet.
func discardStreamWriter(f *excelize.File, sw *excelize.StreamWriter) {
	streams, err := excelizeStreams(f)
	if err != nil {
		return
	}
	path := ""
	for p, candidate := range streams {
		if candidate == sw {
			path = p

			break
		}
	}
	if path == "" {
		return
	}
	if raw, err := streamRawDataValue(sw); err == nil {
		closeStreamRawData(raw)
	}
	delete(streams, path)
	ensureValidWorksheet(f, sw.Sheet, path)
}

func ensureValidWorksheet(f *excelize.File, sheet, path string) {
	if _, ok := f.Sheet.Load(path); ok {
		return
	}
	if _, ok := f.Pkg.Load(path); ok {
		return
	}
	// Flush deletes Sheet/Pkg entries; re-parsing an empty sheet or storing a
	// minimal worksheet keeps the saved archive valid after an error.
	_, _ = f.GetRows(sheet)
	if _, ok := f.Sheet.Load(path); ok {
		return
	}
	if _, ok := f.Pkg.Load(path); ok {
		return
	}
	f.Pkg.Store(path, []byte(xml.Header+`<worksheet xmlns="`+excelize.NameSpaceSpreadSheet.Value+`"><sheetData/></worksheet>`))
}

func excelizeStreams(f *excelize.File) (map[string]*excelize.StreamWriter, error) {
	if f == nil {
		return nil, fmt.Errorf("write: stream: nil workbook file")
	}
	v := reflect.ValueOf(f)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return nil, fmt.Errorf("write: stream: invalid workbook file")
	}
	field := v.Elem().FieldByName("streams")
	if !field.IsValid() || field.Kind() != reflect.Map {
		return nil, fmt.Errorf("write: stream: excelize streams map unavailable")
	}
	if field.IsNil() {
		return nil, nil
	}

	return *(*map[string]*excelize.StreamWriter)(unsafe.Pointer(field.UnsafeAddr())), nil
}

func streamRawDataValue(sw *excelize.StreamWriter) (reflect.Value, error) {
	if sw == nil {
		return reflect.Value{}, fmt.Errorf("write: stream: nil stream writer")
	}
	v := reflect.ValueOf(sw)
	if v.Kind() != reflect.Ptr || v.IsNil() {
		return reflect.Value{}, fmt.Errorf("write: stream: invalid stream writer")
	}
	field := v.Elem().FieldByName("rawData")
	if !field.IsValid() {
		return reflect.Value{}, fmt.Errorf("write: stream: excelize rawData unavailable")
	}

	return reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())), nil
}

func readStreamXML(sw *excelize.StreamWriter) ([]byte, error) {
	raw, err := streamRawDataValue(sw)
	if err != nil {
		return nil, err
	}
	defer closeStreamRawData(raw)
	readerMethod := raw.MethodByName("Reader")
	if !readerMethod.IsValid() {
		return nil, fmt.Errorf("write: stream: excelize rawData reader unavailable")
	}
	out := readerMethod.Call(nil)
	if len(out) != 2 {
		return nil, fmt.Errorf("write: stream: unexpected rawData reader signature")
	}
	if !out[1].IsNil() {
		if err, ok := out[1].Interface().(error); ok {
			return nil, err
		}

		return nil, fmt.Errorf("write: stream: rawData reader failed")
	}
	reader, ok := out[0].Interface().(io.Reader)
	if !ok || reader == nil {
		return nil, fmt.Errorf("write: stream: rawData reader returned nil")
	}

	return io.ReadAll(reader)
}

func closeStreamRawData(raw reflect.Value) {
	closeMethod := raw.MethodByName("Close")
	if closeMethod.IsValid() {
		_ = closeMethod.Call(nil)
	}
}

func streamSetRow(sw *excelize.StreamWriter, row int, values []string, styleIDs []int) error {
	addr, err := excelize.JoinCellName("A", row)
	if err != nil {
		return err
	}
	cells := make([]interface{}, len(values))
	for i, v := range values {
		if i < len(styleIDs) && styleIDs[i] != 0 {
			cells[i] = excelize.Cell{StyleID: styleIDs[i], Value: v}
		} else {
			cells[i] = v
		}
	}

	return sw.SetRow(addr, cells)
}

func anyRowToStrings(row []any) []string {
	out := make([]string, len(row))
	for i, v := range row {
		if v == nil {
			continue
		}
		if s, ok := v.(string); ok {
			out[i] = s

			continue
		}
		out[i] = fmt.Sprint(v)
	}

	return out
}
