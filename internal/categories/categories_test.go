package categories

import "testing"

func TestCategories(t *testing.T) {
	if FullLabel("lunch") != "餐饮 · 午餐" || FullLabel("food") != "餐饮" || FullLabel("=food") != "餐饮 · 未细分" {
		t.Fatal(FullLabel("lunch"), FullLabel("food"), FullLabel("=food"))
	}
	if Get("nope").Label != "nope" || GroupOf("nope").Key != "other" {
		t.Fatal("unknown key")
	}
	if !In("lunch", "food") || In("lunch", "=food") || !In("food", "=food") {
		t.Fatal("In")
	}
	if got := Search("expense", "wc"); len(got) == 0 || got[0].Key != "lunch" && got[0].Label != "午餐" && got[0].Key != "breakfast" {
		t.Fatalf("Search wc: %+v", got)
	}
	if len(Search("expense", "")) != len(Of("expense")) {
		t.Fatal("empty search lists groups")
	}
	if ks := KeysNamed("餐饮"); len(ks) < 2 || ks[0] != "food" {
		t.Fatal(ks)
	}
}
