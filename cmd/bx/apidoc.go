package main

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// apiPartName is a part of a component's API.md split out beside it
// (API-<part>.md), which bx api reads by name.
var apiPartName = regexp.MustCompile(`^API-[a-z0-9]+(-[a-z0-9]+)*\.md$`)

// cmdAPIPart is bx api <component> API-<part>.md: a part its API.md names,
// the file itself, read as the tile's code is (GET /code/file).
func cmdAPIPart(component, part string) error {
	if !apiPartName.MatchString(part) {
		return fmt.Errorf("bx api: %q isn't a part of an API.md (API-<part>.md: lowercase letters, digits and dashes)", part)
	}
	var f struct {
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
		Binary    bool   `json:"binary"`
	}
	if err := apiJSON("GET", "/api/xbin/code/file?component="+url.QueryEscape(component)+"&file="+url.QueryEscape(part), nil, &f); err != nil {
		return err
	}
	if f.Truncated || f.Binary {
		return fmt.Errorf("bx api: %s's %s can't be shown here (too large, or not text)", component, part)
	}
	fmt.Println(strings.TrimSpace(f.Content))
	return nil
}
