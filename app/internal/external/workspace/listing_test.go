package workspace

import (
	"slices"
	"testing"
)

func TestRecordWriterJoinsRecordsSplitAcrossWrites(t *testing.T) {
	const output = "# branch.head main\x002 R. N... 100644 100644 100644 a b R100 new name\x00old name\x00? last\x00cut"
	want := []string{"# branch.head main", "2 R. N... 100644 100644 100644 a b R100 new name", "old name", "? last"}
	for size := 1; size <= len(output); size++ {
		var records []string
		writer := &recordWriter{each: func(record string) { records = append(records, record) }}
		for start := 0; start < len(output); start += size {
			chunk := []byte(output[start:min(start+size, len(output))])
			if n, err := writer.Write(chunk); n != len(chunk) || err != nil {
				t.Fatalf("write = %d, %v", n, err)
			}
			clear(chunk) // the caller reuses its buffer
		}
		if !slices.Equal(records, want) {
			t.Fatalf("with writes of %d bytes: %q", size, records)
		}
	}
}
