package content

import (
	"slices"
	"testing"
)

func TestKeepValues(t *testing.T) {
	got, added := KeepValues([]byte("URL=https\\://dev\nNew=1\nPort=80\n"), []byte("#x\r\nGone=9\r\nURL=https\\://test\r\nPort=443\r\n"))
	if string(got) != "New=1\nPort=443\nURL=https\\://test\n" || !slices.Equal(added, []string{"New"}) {
		t.Errorf("%q %v", got, added)
	}
}
