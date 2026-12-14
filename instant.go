package primegraphcore

import "time"

// instantLayout is the one text every PrimeGraph target writes for a
// `format: date-time` value: UTC, millisecond precision, a literal Z.
const instantLayout = "2006-01-02T15:04:05.000Z"

// InstantText is the canonical wire text of an instant, the form a generated
// model writes a `date-time` field in (`2024-01-02T03:04:05.000Z`). The instant
// is put in UTC first. Sub-millisecond digits are truncated, not rounded, so the
// text never names a later instant than the one held.
func InstantText(t time.Time) string {
	return t.UTC().Format(instantLayout)
}
