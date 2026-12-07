package syncer

// Trails: how a device that downloads a row tells "written by someone who
// had seen my version" from "written over my version, unseen".
//
// The remote takes any upload, so a device that listed the remote before
// another device's upload landed replaces that upload without having read
// it. Nothing in the row said so, and the device whose version was replaced
// took the new one as an ordinary edit. With a trail it can tell.
//
// An uploaded row ends with two fields that are not columns:
//
//	sync_sum    identifies the rest of the body (a hash)
//	sync_trail  the ETags of the remote versions the row was made from,
//	            newest first; "*" last when older ones are not known
//
// A client that does not know these fields keeps them with the row and sends
// them back unchanged when it uploads its own edit (sync_extra). The sum then
// no longer fits the body, which is how such a trail is recognised: it is the
// trail of the version that client downloaded, or of an older one, not of
// the row it came with.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
)

const (
	trailField = "sync_trail"
	sumField   = "sync_sum"
	// trailRest ends a trail whose older versions are not known: the row was
	// first synced before trails, a client without them wrote a version, or
	// the trail was cut at trailMax.
	trailRest = "*"
	trailMax  = 20
)

// sumOf identifies a row's body apart from its trail fields. row must come
// from ParseObj, so that the writer and a reader hash the same text.
func sumOf(row *Obj) string {
	rest := NewObj()
	for _, k := range row.Keys() {
		if k != trailField && k != sumField {
			v, _ := row.Get(k)
			rest.Set(k, v)
		}
	}
	h := sha256.Sum256([]byte(Stringify(rest)))
	return hex.EncodeToString(h[:8])
}

// written is the trail field of a row as it was written, whoever wrote it.
func written(row *Obj) ([]string, bool) {
	v, ok := row.Get(trailField)
	list, isList := v.([]any)
	if !ok || !isList {
		return nil, false
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		s, isString := e.(string)
		if !isString {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// signed reports whether a downloaded row's trail was written with the row.
func signed(row *Obj) bool {
	sum, _ := row.Get(sumField)
	s, ok := sum.(string)
	return ok && s == sumOf(row)
}

// trailIn is the trail of a downloaded row: the versions it was made from,
// or nil when the row does not say (no trail, or one sent back by a client
// that does not know trails).
func trailIn(row *Obj) []string {
	if trail, ok := written(row); ok && signed(row) {
		return trail
	}
	return nil
}

// unseen reports whether a downloaded row was certainly written by someone
// who had not seen the version this device last synced (s). Unknown counts
// as seen: that is what every download was taken for before trails.
func unseen(row *Obj, s rowState) bool {
	theirs, ok := written(row)
	if !ok || s.etag == "" {
		return false
	}
	mine := s.trail
	if !signed(row) {
		// A client without trails wrote the row, starting from a version
		// whose trail is theirs or from a later one written the same way.
		// A version made from this device's would carry this device's trail
		// or a longer one; the trail of one of its ancestors means the row
		// branched off before it.
		if len(theirs) > 0 && theirs[0] == trailRest {
			return false
		}
		for k := 1; k <= len(mine) && mine[k-1] != trailRest; k++ {
			if slices.Equal(mine[k:], theirs) {
				return true
			}
		}
		return false
	}
	for _, e := range theirs {
		switch {
		case e == trailRest:
			return false
		case e == s.etag:
			return false
		case slices.Contains(mine, e):
			return true // reached an ancestor of this device's version first
		}
	}
	// Its whole history, and this device's version is not in it.
	return true
}

// sign ends an upload's body with its sum and trail, and returns the trail.
// s is the row's sync state when it has one (synced): the version the row
// was made from.
func sign(body *Obj, s rowState, synced bool) ([]string, error) {
	trail := []string{}
	if synced {
		trail = append(trail, s.etag)
		if s.etag == "" {
			trail[0] = trailRest
		} else if s.trail == nil {
			trail = append(trail, trailRest)
		} else {
			trail = append(trail, s.trail...)
		}
		if len(trail) > trailMax {
			trail = append(trail[:trailMax-1:trailMax-1], trailRest)
		}
	}
	// Hash the body as a reader will parse it.
	parsed, err := ParseObj(Stringify(body))
	if err != nil {
		return nil, err
	}
	list := make([]any, len(trail))
	for i, e := range trail {
		list[i] = e
	}
	body.Set(sumField, sumOf(parsed))
	body.Set(trailField, list)
	return trail, nil
}

// encodeTrail is a trail as sync_state keeps it; "" for one not known.
func encodeTrail(trail []string) string {
	if trail == nil {
		return ""
	}
	b, _ := json.Marshal(trail)
	return string(b)
}

func decodeTrail(text string) []string {
	if text == "" {
		return nil
	}
	trail := []string{}
	if json.Unmarshal([]byte(text), &trail) != nil {
		return nil
	}
	return trail
}
