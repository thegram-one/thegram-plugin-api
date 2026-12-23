package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/tailscale/hujson"
)

var earlierSource = regexp.MustCompile(`(^|[/:"])(thegram-one|clab-one)/thegram-(plugin|memory|mcp)`)

func earlierPlugin(id string) bool { return strings.HasPrefix(id, "thegram-") }

type marketplace struct {
	Name   string `json:"name"`
	Repo   string `json:"repo"`
	URL    string `json:"url"`
	Origin struct {
		Source string `json:"source"`
	} `json:"marketplaceSource"`
}

func dropMarketplaces(command string, held []marketplace) error {
	for _, each := range held {
		if !slices.ContainsFunc([]string{each.Repo, each.URL, each.Origin.Source}, earlierSource.MatchString) {
			continue
		}
		if _, err := run("", command, "plugin", "marketplace", "remove", each.Name); err != nil {
			return err
		}
	}
	return nil
}

func claudeTidy() error {
	plugins, err := claudePlugins()
	if err != nil {
		return err
	}
	for _, each := range plugins {
		if earlierPlugin(each.ID) {
			if _, err := run("", "claude", "plugin", "uninstall", each.ID); err != nil {
				return err
			}
		}
	}
	said, err := run("", "claude", "plugin", "marketplace", "list", "--json")
	if err != nil {
		return err
	}
	var held []marketplace
	if err := json.Unmarshal([]byte(said), &held); err != nil {
		return err
	}
	return dropMarketplaces("claude", held)
}

func codexTidy() error {
	plugins, err := codexPlugins()
	if err != nil {
		return err
	}
	for _, each := range plugins {
		// Removing one of these would take it from the person's ChatGPT account, on every computer.
		if earlierPlugin(each.PluginID) && !strings.HasSuffix(each.PluginID, "@"+accountMarket) {
			if _, err := run("", "codex", "plugin", "remove", each.PluginID); err != nil {
				return err
			}
		}
	}
	said, err := run("", "codex", "plugin", "marketplace", "list", "--json")
	if err != nil {
		return err
	}
	var held struct {
		Marketplaces []marketplace `json:"marketplaces"`
	}
	if err := json.Unmarshal([]byte(said), &held); err != nil {
		return err
	}
	return dropMarketplaces("codex", held.Marketplaces)
}

func ompPlugins() ([]plugin, error) {
	said, err := run("", "omp", "plugin", "list", "--json")
	if err != nil {
		return nil, err
	}
	var held struct {
		Marketplace []plugin `json:"marketplace"`
	}
	if err := json.Unmarshal([]byte(said), &held); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(held.Marketplace, func(each plugin) bool { return !earlierPlugin(each.ID) }), nil
}

func ompTidy() error {
	plugins, err := ompPlugins()
	if err != nil {
		return err
	}
	for _, each := range plugins {
		if _, err := run("", "omp", "plugin", "uninstall", each.ID); err != nil {
			return err
		}
		if _, from, named := strings.Cut(each.ID, "@"); named {
			if _, err := run("", "omp", "plugin", "marketplace", "remove", from); err != nil {
				return err
			}
		}
	}
	return nil
}

func opencodeTidy() error {
	path := opencodePath()
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !earlierSource.Match(raw) {
		return nil
	}
	if err != nil {
		return err
	}
	return editJSON(path, func(document *hujson.Value, _ string) error {
		for _, key := range []string{"plugins", "plugin"} {
			held := document.Find("/" + key)
			if held == nil {
				continue
			}
			list, listed := held.Value.(*hujson.Array)
			if !listed {
				continue
			}
			list.Elements = slices.DeleteFunc(list.Elements, func(each hujson.Value) bool {
				text, is := each.Value.(hujson.Literal)
				return is && text.Kind() == '"' && earlierSource.MatchString(text.String())
			})
			if root := document.Value.(*hujson.Object); len(list.Elements) == 0 {
				dropAt(root, memberAt(root, key))
			}
		}
		return nil
	})
}
