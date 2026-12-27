package distribution

import (
	"fmt"
	"golang.org/x/sys/windows/registry"
	"os"
	"testing"
)

func TestUserPathPreservesEntries(t *testing.T) {
	name := fmt.Sprintf("Software\\PactTest-%d", os.Getpid())
	key, existing, err := registry.CreateKey(registry.CURRENT_USER, name, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil || existing {
		t.Fatalf("create temporary key: %v", err)
	}
	defer registry.DeleteKey(registry.CURRENT_USER, name)
	defer key.Close()
	if err = key.SetExpandStringValue("Path", `%USERPROFILE%\Tools;C:\Other`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = extendPath(key, `C:\Pact Test`); err != nil {
			t.Fatal(err)
		}
	}
	got, kind, err := key.GetStringValue("Path")
	if err != nil || kind != registry.EXPAND_SZ || got != `C:\Pact Test;%USERPROFILE%\Tools;C:\Other` {
		t.Fatalf("unexpected user path %q (%d), %v", got, kind, err)
	}
}
