package excelizex

import (
	"bufio"
	"encoding/gob"
	"fmt"
	"io"
	"os"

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
	sw, err := w.sheet.wb.f.NewStreamWriter(sheet)
	if err != nil {
		return fmt.Errorf("write: stream writer: %w", err)
	}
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
	dec := gob.NewDecoder(spool.file)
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

	return nil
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
