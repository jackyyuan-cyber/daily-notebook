package store

import (
	"encoding/json"
	"os"
)

func symlink(oldname, newname string) error { return os.Symlink(oldname, newname) }

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
