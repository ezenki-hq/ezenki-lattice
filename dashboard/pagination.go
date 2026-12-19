package dashboard

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"

	"github.com/ezenki-hq/ezenki-lattice/admin"
)

const (
	defaultPageSize = 25
	maximumPageSize = 100
)

func readPage(r *http.Request) (admin.Page, error) {
	return readPageNamed(r, "page", "per_page")
}

func readPageNamed(r *http.Request, pageKey, sizeKey string) (admin.Page, error) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return admin.Page{}, fmt.Errorf("invalid query parameters")
	}
	pageNumber, err := queryInteger(query, pageKey, 1)
	if err != nil || pageNumber < 1 {
		return admin.Page{}, fmt.Errorf("invalid page")
	}
	pageSize, err := queryInteger(query, sizeKey, defaultPageSize)
	if err != nil || pageSize < 1 || pageSize > maximumPageSize {
		return admin.Page{}, fmt.Errorf("invalid page size")
	}
	if pageNumber-1 > math.MaxInt/pageSize {
		return admin.Page{}, fmt.Errorf("page offset is too large")
	}
	return admin.Page{Offset: (pageNumber - 1) * pageSize, Limit: pageSize}, nil
}

func makeLookaheadPagination(r *http.Request, page admin.Page, hasNext bool) PaginationView {
	return makeLookaheadPaginationNamed(r, page, hasNext, "page", "per_page")
}

func makeLookaheadPaginationNamed(r *http.Request, page admin.Page, hasNext bool, pageKey, sizeKey string) PaginationView {
	if page.Limit < 1 {
		page.Limit = defaultPageSize
	}
	current := page.Offset/page.Limit + 1
	view := PaginationView{CurrentPage: current, TotalPages: current, PageSize: page.Limit}
	if page.Offset > 0 {
		view.PreviousURL = paginationURLNamed(r, current-1, page.Limit, pageKey, sizeKey)
	}
	if hasNext {
		view.TotalPages = current + 1
		view.NextURL = paginationURLNamed(r, current+1, page.Limit, pageKey, sizeKey)
	}
	return view
}

func takeLookahead[T any](items []T, limit int) ([]T, bool) {
	if limit < 1 || len(items) <= limit {
		return items, false
	}
	return items[:limit], true
}

func queryInteger(query url.Values, key string, fallback int) (int, error) {
	values, exists := query[key]
	if !exists {
		return fallback, nil
	}
	if len(values) == 0 {
		return 0, fmt.Errorf("empty %s", key)
	}
	for _, value := range values[1:] {
		if value != values[0] {
			return 0, fmt.Errorf("conflicting %s values", key)
		}
	}
	value, err := strconv.Atoi(values[0])
	if err != nil {
		return 0, fmt.Errorf("invalid %s", key)
	}
	return value, nil
}

func makePagination(r *http.Request, page admin.Page, total int64) PaginationView {
	if page.Limit < 1 {
		page.Limit = defaultPageSize
	}
	current := page.Offset/page.Limit + 1
	if current < 1 {
		current = 1
	}
	totalPages64 := int64(1)
	if total > 0 {
		totalPages64 = 1 + (total-1)/int64(page.Limit)
	}
	totalPages := saturatingInt(totalPages64)
	if current > totalPages {
		current = totalPages
	}
	view := PaginationView{CurrentPage: current, TotalPages: totalPages, Total: saturatingInt(total), PageSize: page.Limit}
	if current > 1 {
		view.PreviousURL = paginationURL(r, current-1, page.Limit)
	}
	if current < totalPages {
		view.NextURL = paginationURL(r, current+1, page.Limit)
	}
	return view
}

func paginationURL(r *http.Request, page, pageSize int) string {
	query := r.URL.Query()
	query.Set("page", strconv.Itoa(page))
	query.Set("per_page", strconv.Itoa(pageSize))
	return r.URL.Path + "?" + query.Encode()
}

func paginationURLNamed(r *http.Request, page, pageSize int, pageKey, sizeKey string) string {
	query := r.URL.Query()
	query.Set(pageKey, strconv.Itoa(page))
	query.Set(sizeKey, strconv.Itoa(pageSize))
	return r.URL.Path + "?" + query.Encode()
}

func saturatingInt(value int64) int {
	if value > int64(math.MaxInt) {
		return math.MaxInt
	}
	if value < int64(math.MinInt) {
		return math.MinInt
	}
	return int(value)
}
