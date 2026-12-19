package dashboard

import (
	"net/http/httptest"
	"testing"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

func TestPaginationReadPage(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  admin.Page
		bad   bool
	}{{"", admin.Page{Limit: 25}, false}, {"page=2", admin.Page{Offset: 25, Limit: 25}, false}, {"page=3&per_page=10", admin.Page{Offset: 20, Limit: 10}, false}, {"page=2&page=2", admin.Page{Offset: 25, Limit: 25}, false}, {"page=2&page=3", admin.Page{}, true}, {"page=0", admin.Page{}, true}, {"page=-1", admin.Page{}, true}, {"page=x", admin.Page{}, true}, {"per_page=101", admin.Page{}, true}, {"per_page=10&per_page=20", admin.Page{}, true}, {"page=9223372036854775807&per_page=100", admin.Page{}, true}, {"page=%ZZ", admin.Page{}, true}} {
		t.Run(tc.query, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/?"+tc.query, nil)
			got, err := readPage(r)
			if tc.bad {
				if err == nil {
					t.Fatalf("readPage(%q) = %+v, want error", tc.query, got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("readPage(%q) = %+v, %v; want %+v", tc.query, got, err, tc.want)
			}
		})
	}
}

func TestPaginationPreservesSearchAndPath(t *testing.T) {
	r := httptest.NewRequest("GET", "/admin/components/admins/accounts?q=alice&page=2&per_page=10&sort=name", nil)
	view := makePagination(r, admin.Page{Offset: 10, Limit: 10}, 31)
	if view.CurrentPage != 2 || view.TotalPages != 4 || view.Total != 31 {
		t.Fatalf("pagination metadata = %+v", view)
	}
	if view.PreviousURL != "/admin/components/admins/accounts?page=1&per_page=10&q=alice&sort=name" || view.NextURL != "/admin/components/admins/accounts?page=3&per_page=10&q=alice&sort=name" {
		t.Fatalf("pagination URLs previous=%q next=%q", view.PreviousURL, view.NextURL)
	}
}
