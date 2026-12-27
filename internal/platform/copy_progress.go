package platform

import (
	"strings"
	"time"
	"unicode"
)

type CopyProgress struct {
	BytesDone   int64
	BytesTotal  int64
	CurrentFile string
}

const progressNameRunes = 256

// Имена записей и вывод распаковщика приходят извне, а доходят до интерфейса:
// управляющие символы и перестановки направления заменяются, длина ограничена
// (инвариант 32).
func SanitizeDisplayText(s string, maxRunes int) string {
	runes := []rune(strings.ToValidUTF8(s, "?"))
	for i, r := range runes {
		if r != ' ' && !unicode.IsPrint(r) {
			runes[i] = '?'
		}
	}
	if len(runes) > maxRunes {
		runes = append(runes[:maxRunes], '…')
	}
	return string(runes)
}

const progressInterval = 200 * time.Millisecond

type CopyReporter struct {
	fn      func(CopyProgress)
	total   int64
	done    int64
	current string
	last    time.Time
}

func NewCopyReporter(fn func(CopyProgress), total int64) *CopyReporter {
	return &CopyReporter{fn: fn, total: total}
}

func (r *CopyReporter) SetFile(name string) {
	r.current = SanitizeDisplayText(name, progressNameRunes)
	r.tick()
}

func (r *CopyReporter) Add(n int64) {
	r.done += n
	r.tick()
}

func (r *CopyReporter) Restart() {
	r.done = 0
	r.current = ""
	r.Flush()
}

func (r *CopyReporter) SetPercent(pct int) {
	pct = min(max(pct, 0), 100)
	done := r.total * int64(pct) / 100
	if done <= r.done {
		return
	}
	r.done = done
	r.tick()
}

func (r *CopyReporter) tick() {
	if r.fn == nil {
		return
	}
	now := time.Now()
	if !r.last.IsZero() && now.Sub(r.last) < progressInterval {
		return
	}
	r.last = now
	r.emit()
}

func (r *CopyReporter) Flush() {
	if r.fn == nil {
		return
	}
	r.last = time.Now()
	r.emit()
}

func (r *CopyReporter) emit() {
	r.fn(CopyProgress{BytesDone: r.done, BytesTotal: r.total, CurrentFile: r.current})
}
