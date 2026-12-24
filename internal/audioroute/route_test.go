package audioroute

import "testing"

func TestRouteOwnership(t *testing.T) {
	a, b := &Route{PulseSink: "a"}, &Route{PulseSink: "b"}
	t.Cleanup(func() { Release(a); Release(b) })
	if !Acquire(a) || Current() != a || Acquire(b) {
		t.Fatal("second route stole active route")
	}
	Release(b)
	if Current() != a {
		t.Fatal("unowned release removed active route")
	}
	Release(a)
	if !Acquire(b) || Current() != b {
		t.Fatal("route could not be acquired after release")
	}
	Release(a)
	if Current() != b {
		t.Fatal("stale release removed replacement route")
	}
	Release(b)
	if Current() != nil {
		t.Fatal("route not cleared")
	}
}
