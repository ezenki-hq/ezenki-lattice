package dashboard

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"sort"
)

type WidgetView struct {
	ID, Label, ComponentID string
	Content                template.HTML
	Failed                 bool
}

func overviewWidgets(ctx context.Context, components []registeredComponent, allowed permissionCheck) ([]WidgetView, error) {
	views := make([]WidgetView, 0)
	seen := map[string]struct{}{}
	for _, component := range components {
		id := component.component.ID()
		for _, widget := range component.widgets {
			key := id + "\x00" + widget.ID
			if _, ok := seen[key]; ok {
				return nil, fmt.Errorf("duplicate overview widget ID %q from component %s", widget.ID, id)
			}
			seen[key] = struct{}{}
			if len(widget.RequiredPermissions) > 0 {
				if allowed == nil {
					continue
				}
				ok, err := allowed(id, widget.RequiredPermissions)
				if err != nil {
					return nil, fmt.Errorf("check widget permission %s/%s: %w", id, widget.ID, err)
				}
				if !ok {
					continue
				}
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			content, err := widget.Load(ctx)
			view := WidgetView{ID: widget.ID, Label: widget.Label, ComponentID: id}
			if err != nil {
				view.Failed = true
				views = append(views, view)
				continue
			}
			var buffer bytes.Buffer
			if component.templates == nil {
				err = fmt.Errorf("widget template set unavailable")
			} else {
				err = component.templates.ExecuteTemplate(&buffer, content.Template, content.Data)
			}
			tmpl := buffer.String()
			if err != nil {
				view.Failed = true
			} else {
				view.Content = template.HTML(tmpl)
			}
			views = append(views, view)
		}
	}
	sort.SliceStable(views, func(i, j int) bool {
		a, b := widgetOrder(components, views[i]), widgetOrder(components, views[j])
		if a != b {
			return a < b
		}
		if views[i].ComponentID != views[j].ComponentID {
			return views[i].ComponentID < views[j].ComponentID
		}
		return views[i].ID < views[j].ID
	})
	return views, nil
}

func widgetOrder(components []registeredComponent, view WidgetView) int {
	for _, c := range components {
		if c.component.ID() == view.ComponentID {
			for _, w := range c.widgets {
				if w.ID == view.ID {
					return w.Order
				}
			}
		}
	}
	return 0
}

func overviewFallback(components []registeredComponent, basePath string, allowed permissionCheck) ([]NavigationItem, error) {
	return navigationItems(components, basePath, allowed)
}
