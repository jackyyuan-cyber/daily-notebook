package syncer

import (
	"math"
	"testing"
)

func TestStringifyMatchesJavaScript(t *testing.T) {
	// Expected output from bun: JSON.stringify([...]) of the same values.
	a, b := 0.1, 0.2
	got := Stringify([]any{5e-324, 1.7976931348623157e308, 123e-20, 0.000001, 1e-7, -1.5e300, int64(100), 1e21,
		int64(9007199254740993), math.Copysign(0, -1), a + b, " <>&\u007f\u0000  😀", math.NaN(), math.Inf(1)})
	want := "[5e-324,1.7976931348623157e+308,1.23e-18,0.000001,1e-7,-1.5e+300,100,1e+21,9007199254740992,0,0.30000000000000004,\" <>&\u007f\\u0000  😀\",null,null]"
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestParseKeepsJavaScriptKeyOrder(t *testing.T) {
	v, err := Parse(`{"b":1,"2":2,"a":{"y":1,"x":2,"y":3},"1":[1.0,-0,1e400],"01":0}`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := Stringify(v), `{"1":[1,0,null],"2":2,"b":1,"a":{"y":3,"x":2},"01":0}`; got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if _, err := ParseObj(`[1]`); err == nil {
		t.Fatal("an array is not a row")
	}
	if _, err := Parse(`{} {}`); err == nil {
		t.Fatal("trailing data accepted")
	}
}
