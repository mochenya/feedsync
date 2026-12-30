package model

// Position identifies the last emitted row, including its unique tie-breaker.
type Position struct{ Key, ID int64 }

// Query selects articles. A nil Feeds slice includes archived history.
type Query struct {
	ID           int64
	Feeds        []int64
	Clock        string
	Desc         bool
	Since, Until *int64
	After        *Position
	Limit        int
}

// Position returns the key for continuing after e.
func (e Entry) Position(clock string) Position {
	key := e.Effective.UnixMilli()
	switch clock {
	case "seen":
		key = e.Seen.UnixMilli()
	case "changed":
		key = e.Changed.UnixMilli()
	case "id":
		key = e.ID
	}
	return Position{key, e.ID}
}
