package github

import (
	"context"
	"fmt"

	"github.com/lucaswilliameufrasio/peneira/internal/forge"
)

type contextsConn[T any] struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []T `json:"nodes"`
}

// maxContextPages limita a paginação de checks (100 por página).
const maxContextPages = 20

// allContexts busca as páginas de checks além da primeira. Consulta pelo SHA, e não pelo PR, para não
// misturar checks de commits diferentes se houver um push no meio.
func allContexts[T any](ctx context.Context, c *Client, ref forge.PRRef, sha, fields string, first contextsConn[T]) (nodes []T, more bool, err error) {
	// pullRequest(number:$n) está aqui porque nem todo fields usa $n, e o GraphQL recusa variável ociosa.
	q := `query($o:String!,$r:String!,$n:Int!,$sha:GitObjectID!,$after:String!){repository(owner:$o,name:$r){
 pullRequest(number:$n){number}
 object(oid:$sha){... on Commit{statusCheckRollup{contexts(first:100,after:$after){` + fields + `}}}}}}`
	nodes = first.Nodes
	page := first
	for i := 1; page.PageInfo.HasNextPage; i++ {
		if i >= maxContextPages {
			return nodes, true, nil
		}
		var data struct {
			Repository *struct {
				Object *struct {
					StatusCheckRollup *struct {
						Contexts contextsConn[T] `json:"contexts"`
					} `json:"statusCheckRollup"`
				} `json:"object"`
			} `json:"repository"`
		}
		v := vars(ref)
		v["sha"], v["after"] = sha, page.PageInfo.EndCursor
		if err := c.query(ctx, q, v, &data); err != nil {
			return nil, false, err
		}
		if data.Repository == nil || data.Repository.Object == nil || data.Repository.Object.StatusCheckRollup == nil {
			return nil, false, fmt.Errorf("os checks de %s mudaram durante a leitura; consulte de novo", ref)
		}
		page = data.Repository.Object.StatusCheckRollup.Contexts
		nodes = append(nodes, page.Nodes...)
	}
	return nodes, false, nil
}
