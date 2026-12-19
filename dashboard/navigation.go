package dashboard

import (
	"fmt"
	"sort"
	"strings"
)

type NavigationItem struct {
	ComponentID, ProviderKey string
	NavigationEntry
	URL, IconGlyph string
	Active         bool
}

type permissionCheck func(componentID string, required []string) (bool, error)

func navigationItems(components []registeredComponent, basePath string, allowed permissionCheck) ([]NavigationItem, error) {
	items := make([]NavigationItem, 0)
	for _, component := range components {
		id := component.component.ID()
		for _, entry := range component.navigation {
			if len(entry.RequiredPermissions) > 0 {
				if allowed == nil {
					continue
				}
				ok, err := allowed(id, entry.RequiredPermissions)
				if err != nil {
					return nil, fmt.Errorf("check navigation permission for %s/%s: %w", id, entry.ID, err)
				}
				if !ok {
					continue
				}
			}
			relative := "components/" + id + "/" + entry.Path
			if entry.Path == "" {
				relative = "components/" + id
			}
			url, err := resolveURL(basePath, relative)
			if err != nil {
				return nil, err
			}
			items = append(items, NavigationItem{ComponentID: id, ProviderKey: component.provider, NavigationEntry: entry, URL: url, IconGlyph: iconGlyph(entry.Icon)})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.GroupOrder != b.GroupOrder {
			return a.GroupOrder < b.GroupOrder
		}
		if a.Group != b.Group {
			return strings.ToLower(a.Group) < strings.ToLower(b.Group)
		}
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		if a.ProviderKey != b.ProviderKey {
			return a.ProviderKey < b.ProviderKey
		}
		if a.ComponentID != b.ComponentID {
			return a.ComponentID < b.ComponentID
		}
		return a.ID < b.ID
	})
	return items, nil
}

func iconGlyph(icon string) string {
	switch strings.ToLower(icon) {
	case "home", "overview":
		return "⌂"
	case "users", "admins", "people":
		return "♙"
	case "settings":
		return "⚙"
	case "file", "content":
		return "▤"
	case "shield", "security":
		return "◇"
	case "chart", "reports":
		return "▥"
	default:
		return "▦"
	}
}

type NavigationGroup struct {
	Label string
	Items []NavigationItem
}

func groupNavigation(items []NavigationItem) []NavigationGroup {
	groups := []NavigationGroup{}
	for _, item := range items {
		label := item.Group
		if label == "" {
			label = "General"
		}
		if len(groups) == 0 || groups[len(groups)-1].Label != label {
			groups = append(groups, NavigationGroup{Label: label})
		}
		i := len(groups) - 1
		groups[i].Items = append(groups[i].Items, item)
	}
	return groups
}
