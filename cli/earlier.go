package main

import (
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
		if err := order(command, "plugin", "marketplace", "remove", each.Name); err != nil {
			return err
		}
	}
	return nil
}

func dropPlugins(command, action string, held []plugin) error {
	for _, each := range held {
		if earlierPlugin(each.name()) {
			if err := order(command, "plugin", action, each.name()); err != nil {
				return err
			}
		}
	}
	return nil
}

func claudeTidy() error {
	plugins, err := claudePlugins()
	if err != nil {
		return err
	}
	if err := dropPlugins("claude", "uninstall", plugins); err != nil {
		return err
	}
	var held []marketplace
	if err := read(&held, "claude", "plugin", "marketplace", "list", "--json"); err != nil {
		return err
	}
	return dropMarketplaces("claude", held)
}

func codexTidy() error {
	plugins, err := codexPlugins()
	if err != nil {
		return err
	}
	if err := dropPlugins("codex", "remove", plugins); err != nil {
		return err
	}
	var held struct {
		Marketplaces []marketplace `json:"marketplaces"`
	}
	if err := read(&held, "codex", "plugin", "marketplace", "list", "--json"); err != nil {
		return err
	}
	return dropMarketplaces("codex", held.Marketplaces)
}

func ompPlugins() ([]plugin, error) {
	var held struct {
		Marketplace []plugin `json:"marketplace"`
	}
	err := read(&held, "omp", "plugin", "list", "--json")
	return slices.DeleteFunc(held.Marketplace, func(each plugin) bool { return !earlierPlugin(each.ID) }), err
}

func ompTidy() error {
	plugins, err := ompPlugins()
	if err != nil {
		return err
	}
	for _, each := range plugins {
		if err := order("omp", "plugin", "uninstall", each.ID); err != nil {
			return err
		}
		if _, from, named := strings.Cut(each.ID, "@"); named {
			if err := order("omp", "plugin", "marketplace", "remove", from); err != nil {
				return err
			}
		}
	}
	return nil
}

func opencodeTidy() error {
	return editWhere(opencodePath(), earlierSource.Match, func(document *hujson.Value, _ string) error {
		for _, key := range []string{"plugins", "plugin"} {
			held := document.Find("/" + key)
			if held == nil {
				continue
			}
			list, listed := held.Value.(*hujson.Array)
			if !listed {
				continue
			}
			dropped := dropElements(list, func(each *hujson.Value) bool {
				text, is := each.Value.(hujson.Literal)
				return is && text.Kind() == '"' && earlierSource.MatchString(text.String())
			})
			if root := document.Value.(*hujson.Object); dropped && len(list.Elements) == 0 && bare(list.AfterExtra) {
				dropAt(root, memberAt(root, key))
			}
		}
		return nil
	})
}
