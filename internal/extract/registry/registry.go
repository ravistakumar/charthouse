// Package registry lists every extractor, in a fixed order.
package registry

import (
	"github.com/ravistakumar/charthouse/internal/extract"
	"github.com/ravistakumar/charthouse/internal/extract/components"
	"github.com/ravistakumar/charthouse/internal/extract/decisions"
	"github.com/ravistakumar/charthouse/internal/extract/history"
	"github.com/ravistakumar/charthouse/internal/extract/ownership"
	"github.com/ravistakumar/charthouse/internal/extract/postmortems"
	"github.com/ravistakumar/charthouse/internal/extract/rules"
)

// All returns a fresh instance of every extractor.
func All() []extract.Extractor {
	return []extract.Extractor{
		components.New(),
		components.NewDependencies(),
		ownership.New(),
		decisions.New(),
		rules.New(),
		postmortems.New(),
		history.New(),
	}
}
