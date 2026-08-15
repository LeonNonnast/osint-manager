package sqlite

import "math"

// clampLimit applies the convention that 0 means "no limit" and
// negative values are treated as 0. Positive values are passed
// through unchanged. SQLite supports a max limit via -1 internally;
// we cap at math.MaxInt32 to stay well within the driver's range.
func clampLimit(limit int) int {
	if limit <= 0 {
		return math.MaxInt32
	}
	return limit
}

// clampOffset treats negative offsets as 0. SQLite requires OFFSET
// to be non-negative.
func clampOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}
