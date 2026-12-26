package recall

import "testing"

func TestSourceOrder(t *testing.T) {
	type rec struct {
		p int
		s float64
		x string
	}

	for o, want := range map[SourceOrder]bool{"": true, "score": true, "soft80": true, "soft50": true, "bad": false} {
		if o.Valid() != want {
			t.Fatalf("%q valid=%v want=%v", o, o.Valid(), want)
		}
	}
	old := SourceOrder("")
	if !old.before(0, 1, 0, 9, "z", "a") || old.before(1, 0, 99, 0, "a", "z") {
		t.Fatal("old ordering")
	}
	if !old.before(1, 1, 2, 2, "a", "b") || old.before(1, 1, 2, 2, "b", "a") {
		t.Fatal("old tie")
	}
	sc := SourceOrder("score")
	if !sc.before(1, 0, 9, 5, "z", "a") || sc.before(0, 1, 5, 9, "a", "z") {
		t.Fatal("score strength")
	}
	s8 := SourceOrder("soft80")
	if !s8.before(1, 0, 10, 7, "z", "a") || s8.before(1, 0, 10, 9, "z", "a") {
		t.Fatal("soft80 strength")
	}
	s5 := SourceOrder("soft50")
	if !s5.before(1, 0, 10, 4, "z", "a") || s5.before(1, 0, 10, 6, "z", "a") {
		t.Fatal("soft50 strength")
	}
	if !sc.before(0, 1, 10, 10, "a", "z") || !sc.before(1, 1, 5, 5, "a", "b") || sc.before(1, 1, 5, 5, "b", "a") {
		t.Fatal("ties")
	}
	for _, o := range []SourceOrder{"score", "soft80", "soft50"} {
		if !o.before(1, 2, 0, 999, "z", "a") || o.before(2, 1, 999, 0, "a", "z") {
			t.Fatalf("%s auto tail", o)
		}
		if !o.before(2, 3, 1, 100, "a", "b") || !o.before(3, 3, 10, 1, "b", "a") || !o.before(3, 3, 1, 1, "a", "b") {
			t.Fatalf("%s auto original", o)
		}
	}
	bad := SourceOrder("bad")
	if bad.Valid() {
		t.Fatal("invalid")
	}
	xs := []rec{{0, 9, "a"}, {0, 9, "b"}, {1, 10, "c"}, {1, 10, "d"}, {1, 7, "a"}, {2, 100, "a"}, {2, 100, "b"}, {3, 1, "a"}}
	for _, o := range []SourceOrder{"", "score", "soft80", "soft50"} {
		b := func(i, j int) bool { a, c := xs[i], xs[j]; return o.before(a.p, c.p, a.s, c.s, a.x, c.x) }
		for i := range xs {
			for j := range xs {
				for k := range xs {
					if b(i, j) && b(j, k) && !b(i, k) {
						t.Fatalf("%s not transitive: %d %d %d", o, i, j, k)
					}
				}
			}
		}
	}
}
