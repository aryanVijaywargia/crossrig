package sqlite

import (
	"database/sql/driver"
	"errors"
	"strings"

	moderncsqlite "modernc.org/sqlite"
)

// The function contains_text(text, part) of every connection is 1 when the text has the part, and else 0,
// also for NULL. The part is in lower case, and the letters A to Z of the text are equal to a to z. It is
// instr(lower(text), part) > 0 without a copy of the text, for a search that reads all texts.
func init() {
	moderncsqlite.MustRegisterFunction("contains_text", &moderncsqlite.FunctionImpl{
		NArgs:         2,
		Deterministic: true,
		// The arguments are the memory of SQLite, so nothing may keep them.
		VolatileArgs: true,
		Scalar: func(_ *moderncsqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
			for _, arg := range args {
				if arg == nil {
					return int64(0), nil
				}
			}
			text, isText := args[0].(string)
			part, isPart := args[1].(string)
			if !isText || !isPart {
				return nil, errors.New("contains_text takes two texts")
			}
			if containsText(text, part) {
				return int64(1), nil
			}
			return int64(0), nil
		},
	})
}

// often has the bytes that are frequent in prompts, code and JSON, the most frequent first.
const often = " etaoinsrlcdupmhg\"/.,_-:\\fb0y1vw2k=()345678x9'{}\nqjz"

// containsText looks for the rarest byte of the part, which the processor does for many bytes at once, and
// compares the rest only there.
func containsText(text, part string) bool {
	if part == "" {
		return true
	}
	rarest, best := 0, -1
	for i := range len(part) {
		rank := strings.IndexByte(often, part[i])
		if rank < 0 {
			rank = len(often)
		}
		if rank > best {
			rarest, best = i, rank
		}
	}
	// Each place of the rarest byte with room for the rest of the part, in both cases.
	last := len(text) - len(part) + rarest + 1
	if last <= rarest {
		return false
	}
	small := part[rarest]
	large := small
	if 'a' <= small && small <= 'z' {
		large -= 'a' - 'A'
	}
	next := func(of byte, from int) int {
		if i := strings.IndexByte(text[from:last], of); i >= 0 {
			return from + i
		}
		return last
	}
	atSmall, atLarge := next(small, rarest), last
	if large != small {
		atLarge = next(large, rarest)
	}
	for {
		at := min(atSmall, atLarge)
		if at == last {
			return false
		}
		if equalLower(text[at-rarest:at-rarest+len(part)], part) {
			return true
		}
		if at == atSmall {
			atSmall = next(small, at+1)
		} else {
			atLarge = next(large, at+1)
		}
	}
}

// equalLower compares a text with one in lower case that is as long.
func equalLower(text, lower string) bool {
	for i := range len(lower) {
		c := text[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}
