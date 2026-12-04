package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gagliardetto/solana-go"
	"github.com/stretchr/testify/require"
)

func TestRPCErrorsAreRedacted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<html>unauthorized</html>"))
	}))
	defer srv.Close()

	endpoint := strings.Replace(srv.URL, "http://", "http://user:hunter2pw@", 1) + "/v2/SECRETKEY?token=QUERYTOKEN"
	rpcClient := newRPCClientWithLimitedTransport(endpoint)

	_, err := rpcClient.GetSlot(context.Background(), "")
	require.Error(t, err)
	_, err2 := rpcClient.GetBalance(context.Background(), solana.PublicKey{}, "")
	require.Error(t, err2)

	for _, e := range []error{err, err2} {
		for _, secret := range []string{"hunter2pw", "SECRETKEY", "QUERYTOKEN", "/v2/", "token="} {
			require.NotContains(t, e.Error(), secret)
		}
		require.Contains(t, e.Error(), srv.Listener.Addr().String())
	}
}

func TestRedactorUnparseableAndUnwrap(t *testing.T) {
	r := newURLRedactor("http://a:b@host/key")
	base := context.DeadlineExceeded
	require.ErrorIs(t, r.redact(base), base)
}
