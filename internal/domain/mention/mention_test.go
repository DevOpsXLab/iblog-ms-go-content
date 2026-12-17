package mention

import (
	"slices"
	"testing"
)

func TestParse(t *testing.T) {
	got := Parse("hi @Ann and @bob, mail me@x.dev, @@no, `@code` and @ann again @ab")
	if !slices.Equal(got, []string{"ann", "bob"}) {
		t.Fatalf("got %v", got)
	}
	if n := New("@ann", "@ann @cat"); !slices.Equal(n, []string{"cat"}) {
		t.Fatalf("new = %v", n)
	}
}
