package db

import (
	"slices"
	"testing"
)

func TestHostsOf(t *testing.T) {
	for _, test := range []struct {
		value string
		want  []string
	}{
		{"postgres://app:secret@db:5432/orders", []string{"db"}},
		{"postgres://app:secret@db-2:5432/orders?sslmode=disable", []string{"db-2"}},
		{"postgres://app:p@ss:w0rd@DB/orders", []string{"db"}},
		{"jdbc:mysql://db:3306/orders", []string{"db"}},
		{"mongodb://a:b@db,db-2:27017/x", []string{"db", "db-2"}},
		{"postgres://app:secret@other.example.com/db", []string{"other.example.com"}},
		{"redis://db.example.com:6379", []string{"db.example.com"}},
		{`{"main":"redis://db:6379/0","copy":"redis://db-2"}`, []string{"db", "db-2"}},
		{"db:5432", []string{"db", "5432"}},
		{"host=db-2 port=5432", []string{"host", "db-2", "port", "5432"}},
		{"", nil},
	} {
		if got := hostsOf(test.value); !slices.Equal(got, test.want) {
			t.Errorf("%q = %q, want %q", test.value, got, test.want)
		}
	}
}
