package sqlgen

import (
	"strings"

	"github.com/doug-martin/goqu/v9/exp"
	"github.com/doug-martin/goqu/v9/internal/sb"
	"github.com/doug-martin/goqu/v9/internal/util"
	"github.com/doug-martin/goqu/v9/sqlbuilder"
)

type (
	// An adapter interface to be used by a Dataset to generate SQL for a specific dialect.
	// See DefaultAdapter for a concrete implementation and examples.
	InsertSQLGenerator interface {
		Dialect() string
		Generate(b sqlbuilder.SQLBuilder, clauses exp.InsertClauses)
	}
	// The default adapter. This class should be used when building a new adapter. When creating a new adapter you can
	// either override methods, or more typically update default values.
	// See (github.com/doug-martin/goqu/dialect/postgres)
	insertSQLGenerator struct {
		CommonSQLGenerator
	}
	conflictUpdateBuilder struct {
		sqlbuilder.SQLBuilder
		rowAlias     exp.IdentifierExpression
		usesExcluded bool
	}
	renderedConflictUpdate struct {
		sql   string
		args  []any
		valid bool
	}
	insertSource int
)

const (
	insertSourceValues insertSource = iota
	insertSourceDefaults
	insertSourceQuery
	insertSourceComplete
)

func NewInsertSQLGenerator(dialect, tagName string, do *SQLDialectOptions) InsertSQLGenerator {
	return &insertSQLGenerator{NewCommonSQLGenerator(dialect, tagName, do)}
}

func (isg *insertSQLGenerator) Generate(
	b sqlbuilder.SQLBuilder,
	clauses exp.InsertClauses,
) {
	if len(isg.DialectOptions().InsertSQLOrder) == 0 {
		b.SetError(errStatementNotSupported(isg.Dialect(), "INSERT"))
		return
	}
	if !clauses.HasInto() {
		b.SetError(errNoSourceForInsert)
		return
	}
	if clauses.HasAlias() && isg.DialectOptions().ExcludedStyle != ExcludedRowAliasStyle {
		b.SetError(errInsertRowAliasNotSupported(isg.Dialect()))
		return
	}
	insertClause, err := isg.insertClause(clauses)
	if err != nil {
		b.SetError(err)
		return
	}
	for _, f := range isg.DialectOptions().InsertSQLOrder {
		if b.Error() != nil {
			return
		}
		switch f {
		case CommonTableSQLFragment:
			isg.ExpressionSQLGenerator().Generate(b, clauses.CommonTables())
		case InsertBeingSQLFragment:
			b.Write(insertClause)
		case IntoSQLFragment:
			b.WriteRunes(isg.DialectOptions().SpaceRune)
			isg.ExpressionSQLGenerator().Generate(b, clauses.Into())
		case InsertSQLFragment:
			isg.InsertSQL(b, clauses)
		case ReturningSQLFragment:
			isg.ReturningSQL(b, clauses.Returning())
		default:
			b.SetError(errFragmentNotSupported(isg.Dialect(), "INSERT", f))
		}
	}
}

func (isg *insertSQLGenerator) insertClause(ic exp.InsertClauses) ([]byte, error) {
	if !ic.HasResolution() {
		return isg.DialectOptions().InsertClause, nil
	}
	resolution, ok := isg.DialectOptions().InsertResolutionLookup[ic.Resolution()]
	if !ok {
		return nil, errInsertResolutionNotSupported(isg.Dialect(), ic.Resolution())
	}
	if !resolution.AllowsOnConflictOrRowAlias && (ic.OnConflict() != nil || ic.HasAlias()) {
		return nil, errInsertResolutionWithConflictNotSupported(isg.Dialect(), ic.Resolution())
	}
	return resolution.Clause, nil
}

func (isg *insertSQLGenerator) InsertSQL(b sqlbuilder.SQLBuilder, ic exp.InsertClauses) {
	source := isg.insertSourceSQL(b, ic)
	if source == insertSourceComplete || b.Error() != nil {
		return
	}
	opts := isg.DialectOptions()
	if source == insertSourceDefaults && ic.OnConflict() != nil && opts.SupportsOnConflict && !opts.SupportsConflictWithDefaultValues {
		b.SetError(errConflictWithDefaultValuesNotSupported(isg.Dialect()))
		return
	}
	rowAlias, rendered, err := isg.excludedRowAlias(b.IsPrepared(), ic)
	if err != nil {
		b.SetError(err)
		return
	}
	if ic.HasAlias() && source == insertSourceQuery {
		b.SetError(errInsertRowAliasSelectNotSupported(isg.Dialect()))
		return
	}
	if rowAlias != nil && source == insertSourceQuery {
		b.SetError(errExcludedInsertSelectNotSupported(isg.Dialect()))
		return
	}
	isg.insertAliasAndConflictSQL(b, ic, rowAlias, rendered)
}

func (isg *insertSQLGenerator) insertSourceSQL(b sqlbuilder.SQLBuilder, ic exp.InsertClauses) insertSource {
	if cols := ic.Cols(); cols != nil {
		for _, col := range cols.Columns() {
			if invalid, ok := col.(exp.InvalidExpression); ok {
				b.SetError(invalid.Err())
				return insertSourceValues
			}
		}
	}
	switch {
	case insertSourceCount(ic) > 1:
		b.SetError(errMultipleSourcesForInsert)
	case ic.Rows() != nil && ic.Cols() != nil:
		b.SetError(errColsWithRows)
	case ic.Rows() != nil:
		ie, err := exp.NewInsertExpression(isg.TagName(), ic.Rows()...)
		if err != nil {
			b.SetError(err)
			return insertSourceValues
		}
		isg.InsertExpressionSQL(b, ie)
		if ie.IsInsertFrom() {
			return insertSourceQuery
		}
	case ic.Cols() != nil && !ic.HasCols():
		b.SetError(errEmptyCols)
	case ic.Vals() != nil:
		isg.insertValsSQL(b, ic)
	case ic.HasCols() && ic.HasFrom():
		isg.insertColumnsFromSQL(b, ic)
		return insertSourceComplete
	case ic.HasFrom():
		isg.insertFromSQL(b, ic.From())
		return insertSourceQuery
	case ic.Cols() != nil:
		b.SetError(errColsWithoutValsForInsert)
	default:
		isg.defaultValuesSQL(b)
		return insertSourceDefaults
	}
	return insertSourceValues
}

func insertSourceCount(ic exp.InsertClauses) int {
	count := 0
	for _, has := range []bool{ic.Rows() != nil, ic.Vals() != nil, ic.HasFrom()} {
		if has {
			count++
		}
	}
	return count
}

func (isg *insertSQLGenerator) insertValsSQL(b sqlbuilder.SQLBuilder, ic exp.InsertClauses) {
	vals := ic.Vals()
	switch {
	case len(vals) == 0:
		b.SetError(errEmptyVals)
	case ic.HasCols():
		isg.insertColumnsSQL(b, ic.Cols())
		isg.insertValuesSQL(b, len(ic.Cols().Columns()), vals)
	case len(vals[0]) == 0:
		b.SetError(errEmptyValsRowForInsert)
	default:
		isg.insertValuesSQL(b, len(vals[0]), vals)
	}
}

func (isg *insertSQLGenerator) insertColumnsFromSQL(b sqlbuilder.SQLBuilder, ic exp.InsertClauses) {
	if util.IsNilOrNilPointer(ic.From()) {
		b.SetError(errNilSubquery(ic.From()))
		return
	}
	if !isg.DialectOptions().SupportsNestedWithCTE && hasCommonTables(ic.From()) {
		b.SetError(errNestedCTENotSupported(isg.Dialect()))
		return
	}
	isg.insertColumnsSQL(b, ic.Cols())
	if b.Error() != nil {
		return
	}
	if !ic.HasAlias() && !isg.probesConflictUpdate(ic) {
		isg.insertFromSQL(b, ic.From())
		isg.insertAliasAndConflictSQL(b, ic, nil, renderedConflictUpdate{})
		return
	}
	writeFrom := ic.From().AppendSQL
	if !b.IsPrepared() || !isg.DialectOptions().IncludePlaceholderNum {
		fromBuilder := sb.NewSQLBuilder(b.IsPrepared())
		ic.From().AppendSQL(fromBuilder)
		sql, args, err := fromBuilder.ToSQL()
		sb.ReleaseSQLBuilder(fromBuilder)
		if err != nil {
			b.SetError(err)
			return
		}
		writeFrom = func(b sqlbuilder.SQLBuilder) { b.WriteStrings(sql).WriteArg(args...) }
	}
	rowAlias, rendered, err := isg.excludedRowAlias(b.IsPrepared(), ic)
	if err != nil {
		b.SetError(err)
		return
	}
	if rowAlias == nil && ic.HasAlias() {
		rowAlias = rowAliasTable(ic.Alias())
	}
	if rowAlias == nil {
		b.WriteRunes(isg.DialectOptions().SpaceRune)
		writeFrom(b)
		isg.insertAliasAndConflictSQL(b, ic, nil, rendered)
		return
	}
	isg.insertFromRowAliasSQL(b, writeFrom, ic.Cols(), rowAlias)
	isg.onConflictSQL(b, ic, rowAlias, rendered)
}

func (isg *insertSQLGenerator) insertAliasAndConflictSQL(
	b sqlbuilder.SQLBuilder,
	ic exp.InsertClauses,
	rowAlias exp.IdentifierExpression,
	rendered renderedConflictUpdate,
) {
	if ic.HasAlias() {
		rowAlias = rowAliasTable(ic.Alias())
	}
	if rowAlias != nil {
		b.Write(isg.DialectOptions().AsFragment)
		isg.ExpressionSQLGenerator().Generate(b, rowAlias)
	}
	isg.onConflictSQL(b, ic, rowAlias, rendered)
}

func (isg *insertSQLGenerator) InsertExpressionSQL(b sqlbuilder.SQLBuilder, ie exp.InsertExpression) {
	switch {
	case ie.IsInsertFrom():
		isg.insertFromSQL(b, ie.From())
	case ie.IsEmpty():
		b.SetError(errEmptyRows)
	default:
		isg.insertColumnsSQL(b, ie.Cols())
		isg.insertValuesSQL(b, len(ie.Cols().Columns()), ie.Vals())
	}
}

// Adds the DefaultValuesFragment to an SQL statement
func (isg *insertSQLGenerator) defaultValuesSQL(b sqlbuilder.SQLBuilder) {
	b.Write(isg.DialectOptions().DefaultValuesFragment)
}

func (isg *insertSQLGenerator) insertFromSQL(b sqlbuilder.SQLBuilder, ae exp.AppendableExpression) {
	if util.IsNilOrNilPointer(ae) {
		b.SetError(errNilSubquery(ae))
		return
	}
	if !isg.DialectOptions().SupportsNestedWithCTE && hasCommonTables(ae) {
		b.SetError(errNestedCTENotSupported(isg.Dialect()))
		return
	}
	b.WriteRunes(isg.DialectOptions().SpaceRune)
	ae.AppendSQL(b)
}

func (isg *insertSQLGenerator) insertFromRowAliasSQL(
	b sqlbuilder.SQLBuilder,
	writeFrom func(sqlbuilder.SQLBuilder),
	cols exp.ColumnListExpression,
	rowAlias exp.IdentifierExpression,
) {
	opts := isg.DialectOptions()
	b.WriteRunes(opts.SpaceRune).Write(opts.SelectClause).WriteRunes(opts.SpaceRune, opts.StarRune).
		Write(opts.FromFragment).WriteRunes(opts.SpaceRune, opts.LeftParenRune)
	writeFrom(b)
	b.WriteRunes(opts.RightParenRune)
	b.Write(opts.AsFragment)
	isg.ExpressionSQLGenerator().Generate(b, rowAlias)
	isg.insertColumnsSQL(b, unqualifiedColumns(cols))
}

func unqualifiedColumns(cols exp.ColumnListExpression) exp.ColumnListExpression {
	names := make([]any, 0, len(cols.Columns()))
	for _, col := range cols.Columns() {
		if ident, ok := col.(exp.IdentifierExpression); ok {
			col = exp.NewIdentifierExpression("", "", ident.GetCol())
		}
		names = append(names, col)
	}
	return exp.NewColumnListExpression(nil, "", names...)
}

// Adds the columns list to an insert statement
func (isg *insertSQLGenerator) insertColumnsSQL(b sqlbuilder.SQLBuilder, cols exp.ColumnListExpression) {
	b.WriteRunes(isg.DialectOptions().SpaceRune, isg.DialectOptions().LeftParenRune)
	isg.ExpressionSQLGenerator().Generate(b, cols)
	b.WriteRunes(isg.DialectOptions().RightParenRune)
}

// Adds the values clause to an SQL statement
func (isg *insertSQLGenerator) insertValuesSQL(b sqlbuilder.SQLBuilder, colCount int, values [][]interface{}) {
	opts := isg.DialectOptions()
	b.Write(opts.ValuesFragment)
	for i, row := range values {
		for _, val := range row {
			if invalid, ok := val.(exp.InvalidExpression); ok {
				b.SetError(invalid.Err())
				return
			}
		}
		if len(row) != colCount {
			b.SetError(errRowLengthMismatch(colCount, len(row)))
			return
		}
		if i > 0 {
			b.WriteRunes(opts.CommaRune, opts.SpaceRune)
		}
		b.WriteRunes(opts.LeftParenRune)
		for j, val := range row {
			if j > 0 {
				b.WriteRunes(opts.CommaRune, opts.SpaceRune)
			}
			writeValue(isg.ExpressionSQLGenerator(), opts, b, val)
		}
		b.WriteRunes(opts.RightParenRune)
	}
}

func (isg *insertSQLGenerator) excludedRowAlias(
	isPrepared bool,
	ic exp.InsertClauses,
) (exp.IdentifierExpression, renderedConflictUpdate, error) {
	if !isg.probesConflictUpdate(ic) {
		return nil, renderedConflictUpdate{}, nil
	}
	cu, _ := ic.OnConflict().(exp.ConflictUpdateExpression)
	alias := exp.NewIdentifierExpression("", isg.DialectOptions().ExcludedRowAlias, nil)
	if ic.HasAlias() {
		alias = rowAliasTable(ic.Alias())
	}
	probe := &conflictUpdateBuilder{SQLBuilder: sb.NewSQLBuilder(isPrepared), rowAlias: alias}
	defer sb.ReleaseSQLBuilder(probe.SQLBuilder)
	isg.conflictUpdateSQL(probe, cu)
	sql, args, err := probe.ToSQL()
	if err != nil {
		return nil, renderedConflictUpdate{}, err
	}
	rendered := renderedConflictUpdate{
		sql:   sql,
		args:  args,
		valid: !isPrepared || !isg.DialectOptions().IncludePlaceholderNum,
	}
	if !probe.usesExcluded {
		return nil, rendered, nil
	}
	if alias.IsEmpty() && ic.HasAlias() {
		return nil, renderedConflictUpdate{}, errEmptyInsertAlias
	}
	if alias.IsEmpty() {
		return nil, renderedConflictUpdate{}, errExcludedRowAliasMissing(isg.Dialect())
	}
	if col := alias.GetCol(); alias.GetSchema() != "" || (col != nil && col != "") {
		return nil, renderedConflictUpdate{}, errExcludedRowAliasQualified
	}
	return alias, rendered, nil
}

func (isg *insertSQLGenerator) probesConflictUpdate(ic exp.InsertClauses) bool {
	_, ok := ic.OnConflict().(exp.ConflictUpdateExpression)
	return ok && isg.DialectOptions().ExcludedStyle == ExcludedRowAliasStyle && isg.DialectOptions().SupportsOnConflict
}

func rowAliasTable(alias exp.IdentifierExpression) exp.IdentifierExpression {
	if name, ok := alias.GetCol().(string); ok && name != "" && alias.GetTable() == "" && alias.GetSchema() == "" {
		return exp.NewIdentifierExpression("", name, nil)
	}
	return alias
}

func (isg *insertSQLGenerator) onConflictSQL(
	b sqlbuilder.SQLBuilder,
	ic exp.InsertClauses,
	rowAlias exp.IdentifierExpression,
	rendered renderedConflictUpdate,
) {
	o := ic.OnConflict()
	if o == nil {
		return
	}
	if !isg.DialectOptions().SupportsOnConflict {
		b.SetError(errOnConflictNotSupported(isg.Dialect()))
		return
	}
	b.Write(isg.DialectOptions().ConflictFragment)
	switch t := o.(type) {
	case exp.ConflictUpdateExpression:
		isg.conflictUpdateTargetSQL(b, t.TargetColumn())
		isg.onConflictDoUpdateSQL(b, t, rowAlias, rendered)
	case exp.ConflictNothingExpression:
		isg.ConflictTargetSQL(b, t.Cols())
		if b.Error() != nil {
			return
		}
		if isg.DialectOptions().ConflictDoNothingAsNoOpUpdate {
			isg.noOpConflictUpdateSQL(b, ic)
			return
		}
		b.Write(isg.DialectOptions().ConflictDoNothingFragment)
	default:
		b.SetError(errUnknownConflictExpression(o))
	}
}

func (isg *insertSQLGenerator) noOpConflictUpdateSQL(b sqlbuilder.SQLBuilder, ic exp.InsertClauses) {
	col, ok := isg.firstInsertColumn(ic)
	if !ok {
		b.SetError(errNoOpConflictUpdateWithoutColumns(isg.Dialect()))
		return
	}
	b.Write(isg.DialectOptions().ConflictDoUpdateFragment)
	isg.UpdateExpressionSQL(b, col.Set(col))
}

func (isg *insertSQLGenerator) firstInsertColumn(ic exp.InsertClauses) (exp.IdentifierExpression, bool) {
	cols := ic.Cols()
	if ic.Rows() != nil {
		ie, err := exp.NewInsertExpression(isg.TagName(), ic.Rows()...)
		if err != nil || ie.IsInsertFrom() {
			return nil, false
		}
		cols = ie.Cols()
	}
	if cols == nil || cols.IsEmpty() {
		return nil, false
	}
	col, ok := cols.Columns()[0].(exp.IdentifierExpression)
	return col, ok
}

func (isg *insertSQLGenerator) conflictUpdateTargetSQL(b sqlbuilder.SQLBuilder, target string) {
	opts := isg.DialectOptions()
	switch {
	case target == "":
	case opts.SupportsConflictTarget:
		b.WriteRunes(opts.SpaceRune)
		if strings.HasPrefix(strings.ToLower(target), "on constraint") {
			b.Write([]byte(target))
		} else {
			b.WriteRunes(opts.LeftParenRune).WriteStrings(target).WriteRunes(opts.RightParenRune)
		}
	default:
		b.SetError(errConflictTargetNotSupported(isg.Dialect()))
	}
}

func (isg *insertSQLGenerator) onConflictDoUpdateSQL(
	b sqlbuilder.SQLBuilder,
	o exp.ConflictUpdateExpression,
	rowAlias exp.IdentifierExpression,
	rendered renderedConflictUpdate,
) {
	b.Write(isg.DialectOptions().ConflictDoUpdateFragment)
	if rendered.valid {
		b.WriteStrings(rendered.sql).WriteArg(rendered.args...)
		return
	}
	isg.conflictUpdateSQL(&conflictUpdateBuilder{SQLBuilder: b, rowAlias: rowAlias}, o)
}

func (ub *conflictUpdateBuilder) withBuilder(b sqlbuilder.SQLBuilder) *conflictUpdateBuilder {
	return &conflictUpdateBuilder{SQLBuilder: b, rowAlias: ub.rowAlias}
}

func (isg *insertSQLGenerator) conflictUpdateSQL(b *conflictUpdateBuilder, o exp.ConflictUpdateExpression) {
	update := o.Update()
	if update == nil {
		b.SetError(errConflictUpdateValuesRequired)
		return
	}
	ue, err := exp.NewUpdateExpressions(isg.TagName(), update)
	if err != nil {
		b.SetError(err)
		return
	}
	for _, u := range ue {
		if e, ok := u.Val().(exp.ExcludedExpression); ok && e.GetCol() == "" {
			b.SetError(errExcludedWithoutColumn)
			return
		}
	}
	isg.UpdateExpressionSQL(b, ue...)
	if b.Error() == nil && o.WhereClause() != nil {
		if !isg.DialectOptions().SupportsConflictUpdateWhere {
			b.SetError(errUpsertWithWhereNotSupported(isg.Dialect()))
			return
		}
		isg.WhereSQL(b, o.WhereClause())
	}
}
