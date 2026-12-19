package dashboard

import (
	"context"
	"errors"
	"html/template"
	"testing"
	"testing/fstest"
)

func TestOverviewWidgetsAndFallback(t *testing.T) {
	calls := 0
	comps := []registeredComponent{{provider: "p", component: &testComponent{id: "reports", nav: []NavigationEntry{{ID: "reports", Label: "Reports"}}}, navigation: []NavigationEntry{{ID: "reports", Label: "Reports"}}, widgets: []Widget{
		{ID: "later", Label: "Later", Order: 2, Load: func(context.Context) (WidgetContent, error) {
			calls++
			return WidgetContent{Template: "one", Data: "second"}, nil
		}},
		{ID: "first", Label: "First", Order: 1, Load: func(context.Context) (WidgetContent, error) {
			return WidgetContent{Template: "one", Data: "first"}, nil
		}},
	}}}
	views, err := overviewWidgets(context.Background(), comps, func(_ string, perms []string) (bool, error) { return len(perms) == 0, nil })
	if err != nil || len(views) != 2 || views[0].ID != "first" || calls != 1 {
		t.Fatalf("views=%#v calls=%d err=%v", views, calls, err)
	}
	// Widgets hidden by permission are not invoked.
	hiddenCalls := 0
	hidden := []registeredComponent{{provider: "p", component: &testComponent{id: "hidden"}, widgets: []Widget{{ID: "secret", Label: "Secret", RequiredPermissions: []string{"secret"}, Load: func(context.Context) (WidgetContent, error) { hiddenCalls++; return WidgetContent{}, nil }}}}}
	hiddenViews, err := overviewWidgets(context.Background(), hidden, func(string, []string) (bool, error) { return false, nil })
	if err != nil || len(hiddenViews) != 0 || hiddenCalls != 0 {
		t.Fatalf("hidden widget loaded: %#v calls=%d err=%v", hiddenViews, hiddenCalls, err)
	}
	templatesFor := func(id, body string) *template.Template {
		tmpl, err := prepareResources(id, Resources{Templates: fstest.MapFS{"widget.gohtml": {Data: []byte(`{{define "widget"}}` + body + `{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}})
		if err != nil {
			t.Fatal(err)
		}
		return tmpl
	}
	localIDs := []registeredComponent{{provider: "p", component: &testComponent{id: "one"}, templates: templatesFor("one", "one"), widgets: []Widget{{ID: "summary", Label: "One", Load: func(context.Context) (WidgetContent, error) { return WidgetContent{Template: "widget"}, nil }}}}, {provider: "q", component: &testComponent{id: "two"}, templates: templatesFor("two", "two"), widgets: []Widget{{ID: "summary", Label: "Two", Load: func(context.Context) (WidgetContent, error) { return WidgetContent{Template: "widget"}, nil }}}}}
	views, err = overviewWidgets(context.Background(), localIDs, nil)
	if err != nil || len(views) != 2 || views[0].ID != "summary" || views[1].ID != "summary" {
		t.Fatalf("component-local widget IDs should coexist: views=%#v err=%v", views, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = overviewWidgets(ctx, comps, func(string, []string) (bool, error) { return true, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation: %v", err)
	}
	fallback, err := overviewFallback(comps, "/admin", func(string, []string) (bool, error) { return true, nil })
	if err != nil || len(fallback) == 0 {
		t.Fatalf("fallback=%#v err=%v", fallback, err)
	}
}

func TestOverviewWidgetsUseOwnerTemplatesAndFailIndividually(t *testing.T) {
	firstTemplates, err := prepareResources("first", Resources{Templates: fstest.MapFS{"widget.gohtml": {Data: []byte(`{{define "widget"}}<b>{{.}}</b>{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}})
	if err != nil {
		t.Fatal(err)
	}
	secondTemplates, err := prepareResources("second", Resources{Templates: fstest.MapFS{"widget.gohtml": {Data: []byte(`{{define "widget"}}<i>{{.}}</i>{{end}}`)}}, TemplatePatterns: []string{"*.gohtml"}})
	if err != nil {
		t.Fatal(err)
	}
	components := []registeredComponent{
		{component: &testComponent{id: "first"}, templates: firstTemplates, widgets: []Widget{{ID: "first-widget", Label: "First", Load: func(context.Context) (WidgetContent, error) {
			return WidgetContent{Template: "widget", Data: "first content"}, nil
		}}}},
		{component: &testComponent{id: "second"}, templates: secondTemplates, widgets: []Widget{{ID: "second-widget", Label: "Second", Load: func(context.Context) (WidgetContent, error) {
			return WidgetContent{Template: "widget", Data: "second content"}, nil
		}}, {ID: "broken-widget", Label: "Broken", Order: 10, Load: func(context.Context) (WidgetContent, error) {
			return WidgetContent{Template: "missing", Data: "no"}, nil
		}}}},
	}
	views, err := overviewWidgets(context.Background(), components, nil)
	if err != nil || len(views) != 3 {
		t.Fatalf("views=%#v err=%v", views, err)
	}
	if string(views[0].Content) != "<b>first content</b>" || string(views[1].Content) != "<i>second content</i>" || !views[2].Failed {
		t.Fatalf("widget output not isolated: %#v", views)
	}
}

func TestOverviewFallbackEmpty(t *testing.T) {
	items, err := overviewFallback(nil, "/admin", nil)
	if err != nil || len(items) != 0 {
		t.Fatalf("empty overview fallback=%#v err=%v", items, err)
	}
}
