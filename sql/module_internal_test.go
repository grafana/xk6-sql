package sql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"

	"github.com/grafana/sobek"
	"github.com/stretchr/testify/require"
)

func Test_asSymbol(t *testing.T) {
	t.Parallel()

	symbol := sobek.NewSymbol("foo")

	sym, ok := asSymbol(symbol)

	require.True(t, ok)
	require.Same(t, symbol, sym)

	rt := sobek.New()

	obj := symbol.ToObject(rt)

	sym, ok = asSymbol(obj)

	require.True(t, ok)
	require.Same(t, symbol, sym)

	sym, ok = asSymbol(sobek.Undefined())

	require.False(t, ok)
	require.Nil(t, sym)
}

// failingRowsConnector is a database/sql connector whose queries return a fixed
// number of rows and then end with endErr, like a driver that reports a runtime
// error of the server through rows.Err() once Next() returns false.
type failingRowsConnector struct {
	rows   int
	endErr error
}

func (c failingRowsConnector) Connect(context.Context) (driver.Conn, error) {
	return failingRowsConn(c), nil
}

func (c failingRowsConnector) Driver() driver.Driver { return nil }

type failingRowsConn failingRowsConnector

func (c failingRowsConn) Prepare(string) (driver.Stmt, error) { return nil, driver.ErrSkip }
func (c failingRowsConn) Close() error                        { return nil }
func (c failingRowsConn) Begin() (driver.Tx, error)           { return nil, driver.ErrSkip }

func (c failingRowsConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &failingRows{remaining: c.rows, endErr: c.endErr}, nil
}

type failingRows struct {
	remaining int
	endErr    error
}

func (r *failingRows) Columns() []string { return []string{"n"} }
func (r *failingRows) Close() error      { return nil }

func (r *failingRows) Next(dest []driver.Value) error {
	if r.remaining == 0 {
		return r.endErr
	}

	r.remaining--
	dest[0] = int64(r.remaining)

	return nil
}

func TestDatabase_query_rowsError(t *testing.T) {
	t.Parallel()

	errServer := errors.New("server failed the query while running it")

	tests := []struct {
		name    string
		rows    int
		endErr  error
		want    int
		wantErr error
	}{
		{name: "rows read to the end", rows: 2, endErr: io.EOF, want: 2},
		{name: "error after some rows", rows: 2, endErr: errServer, wantErr: errServer},
		{name: "error before any row", rows: 0, endErr: errServer, wantErr: errServer},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			db := sql.OpenDB(failingRowsConnector{rows: tc.rows, endErr: tc.endErr})
			t.Cleanup(func() { _ = db.Close() })

			dbase := &Database{db: db, ctx: context.Background}

			result, err := dbase.query(context.Background(), "SELECT n")

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				require.Nil(t, result)

				return
			}

			require.NoError(t, err)
			require.Len(t, result, tc.want)
		})
	}
}
