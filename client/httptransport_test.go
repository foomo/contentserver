package client_test

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/foomo/contentserver/v2/client"
	"github.com/foomo/contentserver/v2/content"
	"github.com/foomo/contentserver/v2/pkg/handler"
	"github.com/foomo/contentserver/v2/requests"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest"
)

const pathContentserver = "/contentserver"

func TestInvalidHTTPClientInit(t *testing.T) {
	c, err := client.NewHTTPClient("")
	require.Error(t, err)
	assert.Nil(t, c)

	c, err = client.NewHTTPClient("bogus")
	require.Error(t, err)
	assert.Nil(t, c)

	c, err = client.NewHTTPClient("htt:/notaurl")
	require.Error(t, err)
	assert.Nil(t, c)

	c, err = client.NewHTTPClient("htts://notaurl")
	require.Error(t, err)
	assert.Nil(t, c)

	c, err = client.NewHTTPClient("/path/segment/only")
	require.Error(t, err)
	assert.Nil(t, c)
}

func BenchmarkWebClientAndServerGetContent(b *testing.B) {
	l := zaptest.NewLogger(b)
	server := initHTTPRepoServer(b, l)
	httpClient := newHTTPClient(b, server)
	benchmarkServerAndClientGetContent(b, 30, 100, httpClient)
}

type GetContentClient interface {
	GetContent(ctx context.Context, request *requests.Content) (response *content.SiteContent, err error)
}

func newHTTPClient(tb testing.TB, server *httptest.Server) *client.Client {
	tb.Helper()

	c, err := client.NewHTTPClient(server.URL + pathContentserver)
	require.NoError(tb, err)

	return c
}

func initHTTPRepoServer(tb testing.TB, l *zap.Logger) *httptest.Server {
	tb.Helper()
	r := initRepo(tb, l)

	return httptest.NewServer(handler.NewHTTP(l, r))
}
