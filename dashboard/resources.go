package dashboard

import (
	"fmt"
	"io/fs"
	"strings"
	"text/template"
)

func prepareResources(componentID string, resources Resources) (*template.Template, error) {
	if !componentIDPattern.MatchString(componentID) {
		return nil, fmt.Errorf("invalid component ID %q", componentID)
	}
	for name, fn := range resources.Funcs {
		if !validTemplateFuncName(name) {
			return nil, fmt.Errorf("invalid template function name %q", name)
		}
		if strings.HasPrefix(name, "dashboard") {
			return nil, fmt.Errorf("template function %q is reserved", name)
		}
		if fn == nil {
			return nil, fmt.Errorf("template function %q is nil", name)
		}
	}
	root := template.New("component:" + componentID).Funcs(resources.Funcs)
	if resources.Templates == nil {
		if len(resources.TemplatePatterns) > 0 {
			return nil, fmt.Errorf("component %q declares templates without a template filesystem", componentID)
		}
		return root, nil
	}
	if len(resources.TemplatePatterns) == 0 {
		return nil, fmt.Errorf("component %q template patterns are empty", componentID)
	}
	for _, pattern := range resources.TemplatePatterns {
		if !fs.ValidPath(pattern) {
			return nil, fmt.Errorf("invalid template pattern %q", pattern)
		}
		matches, err := fs.Glob(resources.Templates, pattern)
		if err != nil {
			return nil, err
		}
		if len(matches) == 0 {
			return nil, fmt.Errorf("template pattern %q matched no files", pattern)
		}
		for _, name := range matches {
			if strings.HasPrefix(name, ".") {
				return nil, fmt.Errorf("dotfile templates are not allowed")
			}
			if _, err := root.ParseFS(resources.Templates, name); err != nil {
				return nil, fmt.Errorf("parse component template %q: %w", name, err)
			}
		}
	}
	for _, tmpl := range root.Templates() {
		if strings.HasPrefix(tmpl.Name(), "dashboard.") {
			return nil, fmt.Errorf("template %q is reserved", tmpl.Name())
		}
	}
	return root, nil
}

func validTemplateFuncName(name string) bool {
	if name == "" {
		return false
	}
	for i, r := range name {
		if i == 0 {
			if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
				return false
			}
			continue
		}
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
