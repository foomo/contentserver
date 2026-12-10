package repo

import (
	"github.com/foomo/contentserver/v2/content"
)

type RepoDimension struct {
	Dimension string
	Node      *content.RepoNode
}
