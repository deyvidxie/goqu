package goqu

import (
	"strings"

	"github.com/doug-martin/goqu/v9/exec"
	"github.com/doug-martin/goqu/v9/exp"
	"github.com/doug-martin/goqu/v9/internal/sb"
	"github.com/doug-martin/goqu/v9/internal/util"
	"github.com/doug-martin/goqu/v9/sqlbuilder"
)

type InsertDataset struct {
	dialect      SQLDialect
	clauses      exp.InsertClauses
	isPrepared   prepared
	queryFactory exec.QueryFactory
	tagName      string
	requestedTag tagRequest
	err          error
}

func newInsertDataset(d string, requestedTag tagRequest, queryFactory exec.QueryFactory) *InsertDataset {
	tagName := requestedTag.resolve(d)
	dialect, err := dialectFor(d, tagName)
	return &InsertDataset{
		clauses:      exp.NewInsertClauses(),
		dialect:      dialect,
		err:          err,
		queryFactory: queryFactory,
		tagName:      tagName,
		requestedTag: requestedTag,
	}
}

// Creates a new InsertDataset for the provided table. Using this method will only allow you
// to create SQL user Database#From to create an InsertDataset with query capabilities
func Insert(table interface{}) *InsertDataset {
	return newInsertDataset("default", tagRequest{}, nil).Into(table)
}

// Set the parameter interpolation behavior. See examples
//
// prepared: If true the dataset WILL NOT interpolate the parameters.
func (id *InsertDataset) Prepared(prepared bool) *InsertDataset {
	ret := id.copy(id.clauses)
	ret.isPrepared = preparedFromBool(prepared)
	return ret
}

func (id *InsertDataset) IsPrepared() bool {
	return id.isPrepared.Bool()
}

// Sets the adapter used to serialize values and create the SQL statement
func (id *InsertDataset) WithDialect(dl string) *InsertDataset {
	ds := id.copy(id.GetClauses())
	ds.tagName = ds.requestedTag.resolve(dl)
	dialect, err := dialectFor(dl, ds.tagName)
	ds.dialect = dialect
	return ds.SetError(err)
}

// Returns the current adapter on the dataset
func (id *InsertDataset) Dialect() SQLDialect {
	return id.dialect
}

// Returns the current adapter on the dataset
func (id *InsertDataset) SetDialect(dialect SQLDialect) *InsertDataset {
	cd := id.copy(id.GetClauses())
	cd.dialect = dialect
	return cd
}

func (id *InsertDataset) Expression() exp.Expression {
	return id
}

// Clones the dataset
func (id *InsertDataset) Clone() exp.Expression {
	return id.copy(id.clauses)
}

// Returns the current clauses on the dataset.
func (id *InsertDataset) GetClauses() exp.InsertClauses {
	return id.clauses
}

// used interally to copy the dataset
func (id *InsertDataset) copy(clauses exp.InsertClauses) *InsertDataset {
	return &InsertDataset{
		dialect:      id.dialect,
		clauses:      clauses,
		isPrepared:   id.isPrepared,
		queryFactory: id.queryFactory,
		tagName:      id.tagName,
		requestedTag: id.requestedTag,
		err:          id.err,
	}
}

// Creates a WITH clause for a common table expression (CTE).
//
// The name will be available to SELECT from in the associated query; and can optionally
// contain a list of column names "name(col1, col2, col3)".
//
// The name will refer to the results of the specified subquery.
func (id *InsertDataset) With(name string, subquery exp.Expression) *InsertDataset {
	if strings.TrimSpace(name) == "" {
		return id.copy(id.clauses).SetError(errEmptyCTEName)
	}
	return id.copy(id.clauses.CommonTablesAppend(exp.NewCommonTableExpression(false, name, subquery)))
}

// Creates a WITH RECURSIVE clause for a common table expression (CTE)
//
// The name will be available to SELECT from in the associated query; and must
// contain a list of column names "name(col1, col2, col3)" for a recursive clause.
//
// The name will refer to the results of the specified subquery. The subquery for
// a recursive query will always end with a UNION or UNION ALL with a clause that
// refers to the CTE by name.
func (id *InsertDataset) WithRecursive(name string, subquery exp.Expression) *InsertDataset {
	if strings.TrimSpace(name) == "" {
		return id.copy(id.clauses).SetError(errEmptyCTEName)
	}
	return id.copy(id.clauses.CommonTablesAppend(exp.NewCommonTableExpression(true, name, subquery)))
}

// Sets the table to insert INTO. This return a new dataset with the original table replaced. See examples.
// You can pass in the following.
//
//	string: Will automatically be turned into an identifier
//	Expression: Any valid expression (IdentifierExpression, AliasedExpression, Literal, etc.)
func (id *InsertDataset) Into(into interface{}) *InsertDataset {
	switch t := into.(type) {
	case exp.Expression:
		return id.copy(id.clauses.SetInto(t))
	case string:
		return id.copy(id.clauses.SetInto(exp.ParseIdentifier(t)))
	default:
		return id.copy(id.clauses).SetError(errUnsupportedTableType(into))
	}
}

// Sets the Columns to insert into
func (id *InsertDataset) Cols(cols ...interface{}) *InsertDataset {
	cl := exp.NewColumnListExpression(nil, id.tagName, cols...)
	if cl.IsEmpty() {
		return id.copy(id.clauses).SetError(errEmptyCols)
	}
	return id.copy(id.clauses.SetCols(cl))
}

// Clears the Columns to insert into
func (id *InsertDataset) ClearCols() *InsertDataset {
	return id.copy(id.clauses.SetCols(nil))
}

// Adds columns to the current list of columns clause. See examples
func (id *InsertDataset) ColsAppend(cols ...interface{}) *InsertDataset {
	cl := exp.NewColumnListExpression(nil, id.tagName, cols...)
	if cl.IsEmpty() {
		return id.copy(id.clauses).SetError(errEmptyColsAppend)
	}
	return id.copy(id.clauses.ColsAppend(cl))
}

// Adds a subquery to the insert. See examples.
func (id *InsertDataset) FromQuery(from exp.AppendableExpression) *InsertDataset {
	if util.IsNilOrNilPointer(from) {
		return id.copy(id.clauses).SetError(errNilInsertSource(from))
	}
	if sds, ok := from.(*SelectDataset); ok {
		if sds.err != nil {
			return id.copy(id.clauses).SetError(sds.err)
		}
		if sds.dialect.Dialect() != "default" && id.dialect.Dialect() != sds.dialect.Dialect() {
			return id.copy(id.clauses).SetError(errIncompatibleInsertDialects(id.dialect.Dialect(), sds.dialect.Dialect()))
		}
		sds.dialect = id.dialect
	}
	return id.copy(id.clauses.SetFrom(from))
}

func (id *InsertDataset) ClearFromQuery() *InsertDataset {
	return id.copy(id.clauses.SetFrom(nil))
}

// Manually set values to insert See examples.
func (id *InsertDataset) Vals(vals ...[]interface{}) *InsertDataset {
	if len(vals) == 0 {
		return id.copy(id.clauses).SetError(errEmptyVals)
	}
	return id.copy(id.clauses.ValsAppend(vals))
}

// Clears the values. See examples.
func (id *InsertDataset) ClearVals() *InsertDataset {
	return id.copy(id.clauses.SetVals(nil))
}

// Insert rows. Rows can be a map, goqu.Record or struct. See examples.
func (id *InsertDataset) Rows(rows ...interface{}) *InsertDataset {
	if len(rows) == 0 {
		return id.copy(id.clauses).SetError(errEmptyRows)
	}
	return id.copy(id.clauses.SetRows(rows))
}

// Clears the rows for this insert dataset. See examples.
func (id *InsertDataset) ClearRows() *InsertDataset {
	return id.copy(id.clauses.SetRows(nil))
}

// Adds a RETURNING clause to the dataset if the adapter supports it See examples.
func (id *InsertDataset) Returning(returning ...interface{}) *InsertDataset {
	cols := exp.NewColumnListExpression(nil, id.tagName, returning...)
	if cols.IsEmpty() {
		return id.copy(id.clauses).SetError(errEmptyReturning)
	}
	return id.copy(id.clauses.SetReturning(cols))
}

func (id *InsertDataset) ClearReturning() *InsertDataset {
	return id.copy(id.clauses.SetReturning(nil))
}

func (id *InsertDataset) ClearWith() *InsertDataset {
	return id.copy(id.clauses.ClearCommonTables())
}

// Adds an (ON CONFLICT/ON DUPLICATE KEY) clause to the dataset if the dialect supports it. See examples.
func (id *InsertDataset) OnConflict(conflict exp.ConflictExpression) *InsertDataset {
	if util.IsNilOrNilPointer(conflict) {
		return id.copy(id.clauses).SetError(errNilOnConflict)
	}
	return id.copy(id.clauses.SetOnConflict(conflict))
}

// Clears the on conflict clause. See example
func (id *InsertDataset) ClearOnConflict() *InsertDataset {
	return id.copy(id.clauses.SetOnConflict(nil))
}

func (id *InsertDataset) Resolution(resolution exp.InsertResolution) *InsertDataset {
	if !resolution.IsValid() {
		return id.copy(id.clauses).SetError(errInvalidInsertResolution(resolution))
	}
	return id.copy(id.clauses.SetResolution(resolution))
}

func (id *InsertDataset) ClearResolution() *InsertDataset {
	return id.copy(id.clauses.SetResolution(0))
}

// Get any error that has been set or nil if no error has been set.
func (id *InsertDataset) Error() error {
	return id.err
}

// Set an error on the dataset if one has not already been set. This error will be returned by a future call to Error
// or as part of ToSQL. This can be used by end users to record errors while building up queries without having to
// track those separately.
func (id *InsertDataset) SetError(err error) *InsertDataset {
	if id.err == nil {
		id.err = err
	}

	return id
}

// Generates the default INSERT statement. If Prepared has been called with true then the statement will not be
// interpolated. See examples. When using structs you may specify a column to be skipped in the insert, (e.g. id) by
// specifying a goqu tag with `skipinsert`
//
//	type Item struct{
//	   Id   uint32 `db:"id" goqu:"skipinsert"`
//	   Name string `db:"name"`
//	}
//
// rows: variable number arguments of either map[string]interface, Record, struct, or a single slice argument of the
// accepted types.
//
// Errors:
//   - There is no INTO clause
//   - Different row types passed in, all rows must be of the same type
//   - Maps with different numbers of K/V pairs
//   - Rows of different lengths, (i.e. (Record{"name": "a"}, Record{"name": "a", "age": 10})
//   - Error generating SQL
func (id *InsertDataset) ToSQL() (sql string, params []interface{}, err error) {
	builder := id.insertSQLBuilder()
	defer sb.ReleaseSQLBuilder(builder)
	return builder.ToSQL()
}

// Appends this Dataset's INSERT statement to the SQLBuilder
// This is used internally when using inserts in CTEs
func (id *InsertDataset) AppendSQL(b sqlbuilder.SQLBuilder) {
	if id.err != nil {
		b.SetError(id.err)
		return
	}
	id.dialect.ToInsertSQL(b, id.GetClauses())
}

func (id *InsertDataset) GetAs() exp.IdentifierExpression {
	return id.clauses.Alias()
}

// Sets the INSERT row alias; dialects whose ExcludedStyle is not ExcludedRowAliasStyle return an UnsupportedError,
// as does an INSERT … SELECT without Cols.
func (id *InsertDataset) As(alias string) *InsertDataset {
	return id.copy(id.clauses.SetAlias(T(alias)))
}

func (id *InsertDataset) ClearAlias() *InsertDataset {
	return id.copy(id.clauses.SetAlias(nil))
}

func (id *InsertDataset) ReturnsColumns() bool {
	return id.clauses.HasReturning()
}

// Generates the INSERT sql, and returns an QueryExecutor struct with the sql set to the INSERT statement
//
//	db.Insert("test").Rows(Record{"name":"Bob"}).Executor().Exec()
func (id *InsertDataset) Executor() exec.QueryExecutor {
	if id.queryFactory == nil {
		return noDatabaseExecutor(id.tagName)
	}
	builder := id.insertSQLBuilder()
	defer sb.ReleaseSQLBuilder(builder)
	return id.queryFactory.FromSQLBuilder(builder)
}

func (id *InsertDataset) insertSQLBuilder() sqlbuilder.SQLBuilder {
	buf := sb.NewSQLBuilder(id.isPrepared.Bool())
	if id.err != nil {
		return buf.SetError(id.err)
	}
	if buf.IsPrepared() {
		// every value becomes an argument: allocate them once instead of growing repeatedly for bulk inserts
		totalArgs := 0
		for _, row := range id.clauses.Vals() {
			totalArgs += len(row)
		}
		buf.GrowArgs(totalArgs)
	}
	id.dialect.ToInsertSQL(buf, id.clauses)
	return buf
}
