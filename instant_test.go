package primegraphcore

import (
	"encoding/json"
	"testing"
	"time"
)

func TestInstantText(t *testing.T) {
	cases := []struct {
		name  string
		value time.Time
		want  string
	}{
		{
			name:  "whole second carries three zero digits",
			value: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC),
			want:  "2024-01-02T03:04:05.000Z",
		},
		{
			name:  "milliseconds are kept",
			value: time.Date(2024, 1, 2, 3, 4, 5, 120_000_000, time.UTC),
			want:  "2024-01-02T03:04:05.120Z",
		},
		{
			// Truncated, not rounded: the text never names a later instant.
			name:  "sub-millisecond digits are truncated",
			value: time.Date(2024, 1, 2, 3, 4, 5, 999_999_999, time.UTC),
			want:  "2024-01-02T03:04:05.999Z",
		},
		{
			name:  "an offset is normalised to UTC",
			value: time.Date(2024, 1, 2, 23, 30, 0, 0, time.FixedZone("minus5", -5*3600)),
			want:  "2024-01-03T04:30:00.000Z",
		},
		{
			name:  "the zero of a date-time is the epoch",
			value: time.Unix(0, 0),
			want:  "1970-01-01T00:00:00.000Z",
		},
		{
			name:  "a year below 1000 is padded to four digits",
			value: time.Date(7, 3, 5, 6, 7, 8, 0, time.UTC),
			want:  "0007-03-05T06:07:08.000Z",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := InstantText(c.value); got != c.want {
				t.Fatalf("InstantText = %q, want %q", got, c.want)
			}
		})
	}
}

func TestNullableTimeWritesTheInstantText(t *testing.T) {
	at := time.Date(2024, 3, 5, 6, 7, 8, 9_000_000, time.FixedZone("plus2", 2*3600))
	written, err := json.Marshal(NewNullableTime(&at))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(written) != `"2024-03-05T04:07:08.009Z"` {
		t.Fatalf("NullableTime wrote %s", written)
	}
	written, err = json.Marshal(NewNullableTime(nil))
	if err != nil {
		t.Fatalf("marshal null: %v", err)
	}
	if string(written) != "null" {
		t.Fatalf("a null NullableTime wrote %s", written)
	}
}
