package main

import (
	"path/filepath"
	"testing"
)

func TestEnvOn(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "FALSE": false, "1": true, "yes": true} {
		t.Setenv("LR_TEST_FLAG", v)
		if envOn("LR_TEST_FLAG") != want {
			t.Errorf("%q: want %v", v, want)
		}
	}
}

func TestStoreRefusesNewerDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	st.db.Exec("PRAGMA user_version = 99")
	st.db.Close()
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a database from a newer version must not be opened")
	}
}
