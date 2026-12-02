package sqlite3_test

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"github.com/doug-martin/goqu/v9"
	"github.com/doug-martin/goqu/v9/dialect/sqlite3"
	"github.com/doug-martin/goqu/v9/exp"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
)

const (
	dropTable   = "DROP TABLE IF EXISTS `entry`;"
	createTable = "CREATE  TABLE `entry` (" +
		"`id` INTEGER PRIMARY KEY," +
		"`int` INT NOT NULL ," +
		"`float` FLOAT NOT NULL ," +
		"`string` VARCHAR(255) NOT NULL ," +
		"`time` DATETIME NOT NULL ," +
		"`bool` TINYINT NOT NULL ," +
		"`bytes` BLOB NOT NULL" +
		");"
	insertDefaultRecords = "INSERT INTO `entry` (`int`, `float`, `string`, `time`, `bool`, `bytes`) VALUES" +
		"(0, 0.000000, '0.000000', '2015-02-22 18:19:55+00:00', 1,  '0.000000')," +
		"(1, 0.100000, '0.100000', '2015-02-22 19:19:55+00:00', 0, '0.100000')," +
		"(2, 0.200000, '0.200000', '2015-02-22 20:19:55+00:00', 1,  '0.200000')," +
		"(3, 0.300000, '0.300000', '2015-02-22 21:19:55+00:00', 0, '0.300000')," +
		"(4, 0.400000, '0.400000', '2015-02-22 22:19:55+00:00', 1,  '0.400000')," +
		"(5, 0.500000, '0.500000', '2015-02-22 23:19:55+00:00', 0, '0.500000')," +
		"(6, 0.600000, '0.600000', '2015-02-23 00:19:55+00:00', 1,  '0.600000')," +
		"(7, 0.700000, '0.700000', '2015-02-23 01:19:55+00:00', 0, '0.700000')," +
		"(8, 0.800000, '0.800000', '2015-02-23 02:19:55+00:00', 1,  '0.800000')," +
		"(9, 0.900000, '0.900000', '2015-02-23 03:19:55+00:00', 0, '0.900000');"
)

var dbURI = ":memory:"

type (
	sqlite3Suite struct {
		suite.Suite
		db *goqu.Database
	}
	entry struct {
		ID     uint32    `db:"id" goqu:"skipinsert,skipupdate"`
		Int    int       `db:"int"`
		Float  float64   `db:"float"`
		String string    `db:"string"`
		Time   time.Time `db:"time"`
		Bool   bool      `db:"bool"`
		Bytes  []byte    `db:"bytes"`
	}
	entryTestCase struct {
		ds    *goqu.SelectDataset
		len   int
		check func(entry entry, index int)
		err   string
	}
)

func (st *sqlite3Suite) SetupSuite() {
	db, err := sql.Open("sqlite3", dbURI)
	if err != nil {
		panic(err.Error())
	}
	st.db = goqu.New("sqlite3", db)
}

func (st *sqlite3Suite) assertSQL(cases ...sqlTestCase) {
	for i, c := range cases {
		actualSQL, actualArgs, err := c.ds.ToSQL()
		if c.err == "" {
			st.NoError(err, "test case %d failed", i)
		} else {
			st.EqualError(err, c.err, "test case %d failed", i)
		}
		st.Equal(c.sql, actualSQL, "test case %d failed", i)
		if c.isPrepared && c.args != nil || len(c.args) > 0 {
			st.Equal(c.args, actualArgs, "test case %d failed", i)
		} else {
			st.Empty(actualArgs, "test case %d failed", i)
		}
	}
}

func (st *sqlite3Suite) assertEntries(cases ...entryTestCase) {
	for i, c := range cases {
		var entries []entry
		err := c.ds.ScanStructs(&entries)
		if c.err == "" {
			st.NoError(err, "test case %d failed", i)
		} else {
			st.EqualError(err, c.err, "test case %d failed", i)
		}
		st.Len(entries, c.len)
		for index, entry := range entries {
			c.check(entry, index)
		}
	}
}

func (st *sqlite3Suite) SetupTest() {
	if _, err := st.db.Exec(dropTable); err != nil {
		panic(err)
	}
	if _, err := st.db.Exec(createTable); err != nil {
		panic(err)
	}
	if _, err := st.db.Exec(insertDefaultRecords); err != nil {
		panic(err)
	}
}

func (st *sqlite3Suite) TestTimeFunctions() {
	for _, prepared := range []bool{false, true} {
		ds := st.db.From("entry").Prepared(prepared)
		count, err := ds.Where(goqu.C("time").Lt(goqu.Now())).Count()
		st.Require().NoError(err)
		st.Equal(int64(10), count)

		count, err = ds.Where(goqu.UTCTimestamp(3).Gt(goqu.C("time"))).Count()
		st.Require().NoError(err)
		st.Equal(int64(10), count)

		_, err = ds.Where(goqu.C("time").Lt(goqu.Now().Sub(goqu.Interval(1, "day")))).Count()
		st.EqualError(err, "goqu: dialect does not support Interval [dialect=sqlite3]")
	}

	var utc, local []string
	st.Require().NoError(st.db.Select(goqu.UTCTimestamp(3)).ScanVals(&utc))
	st.Require().NoError(st.db.Select(goqu.Now()).ScanVals(&local))
	utcTime, err := time.ParseInLocation("2006-01-02 15:04:05.000", utc[0], time.UTC)
	st.Require().NoError(err)
	localTime, err := time.ParseInLocation(time.DateTime, local[0], time.Local)
	st.Require().NoError(err)
	st.WithinDuration(time.Now(), utcTime, time.Minute)
	st.WithinDuration(time.Now(), localTime, time.Minute)
}

func (st *sqlite3Suite) TestAggregateOrderBy() {
	for _, prepared := range []bool{false, true} {
		var joined string
		found, err := st.db.From("entry").Prepared(prepared).
			Select(goqu.Func("group_concat", goqu.C("int"), ",").OrderBy(goqu.C("int").Desc())).
			Where(goqu.C("int").Lt(3)).
			ScanVal(&joined)
		st.Require().NoError(err, "prepared=%v", prepared)
		st.True(found)
		st.Equal("2,1,0", joined, "prepared=%v", prepared)
	}
}

func (st *sqlite3Suite) TestSelectSQL() {
	ds := st.db.From("entry")
	st.assertSQL(
		sqlTestCase{ds: ds.Select("id", "float", "string", "time", "bool"), sql: "SELECT `id`, `float`, `string`, `time`, `bool` FROM `entry`"},
		sqlTestCase{ds: ds.Where(goqu.C("int").Eq(10)), sql: "SELECT * FROM `entry` WHERE (`int` = 10)"},
		sqlTestCase{
			ds:   ds.Prepared(true).Where(goqu.L("? = ?", goqu.C("int"), 10)),
			sql:  "SELECT * FROM `entry` WHERE `int` = ?",
			args: []interface{}{int64(10)},
		},
	)
}

func (st *sqlite3Suite) TestCompoundQueries() {
	ds1 := st.db.From("entry").Select("int").Where(goqu.C("int").Gt(0))
	ds2 := st.db.From("entry").Select("int").Where(goqu.C("int").Gt(5))

	var ids []int64
	err := ds1.Union(ds2).ScanVals(&ids)
	st.NoError(err)
	st.Equal([]int64{1, 2, 3, 4, 5, 6, 7, 8, 9}, ids)

	ids = ids[0:0]
	err = ds1.UnionAll(ds2).ScanVals(&ids)
	st.NoError(err)
	st.Equal([]int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 6, 7, 8, 9}, ids)

	ids = ids[0:0]
	err = ds1.Intersect(ds2).ScanVals(&ids)
	st.NoError(err)
	st.Equal([]int64{6, 7, 8, 9}, ids)
}

func (st *sqlite3Suite) TestInterpolatedTimeVersusPreparedBinding() {
	at := time.Date(2016, 1, 2, 3, 4, 5, 123456789, time.UTC)
	ds := st.db.From("entry")
	for _, prepared := range []bool{false, true} {
		_, err := ds.Prepared(prepared).Insert().
			Rows(entry{Int: 100, Float: 1, String: "at", Time: at, Bool: true, Bytes: []byte("at")}).Executor().Exec()
		st.Require().NoError(err)
	}
	for _, prepared := range []bool{false, true} {
		count, err := ds.Prepared(prepared).Where(goqu.C("time").Eq(at)).Count()
		st.Require().NoError(err)
		st.Equal(int64(2), count, "prepared=%t", prepared)
	}

	offset := at.In(time.FixedZone("", 5*60*60))
	for _, prepared := range []bool{false, true} {
		count, err := ds.Prepared(prepared).Where(goqu.C("time").Eq(offset)).Count()
		st.Require().NoError(err)
		st.Equal(map[bool]int64{false: 2, true: 0}[prepared], count, "prepared binds its own zone, prepared=%t", prepared)
	}
}

func (st *sqlite3Suite) TestQuery() {
	ds := st.db.From("entry")
	floatVal := float64(0)
	baseDate, err := time.Parse(sqlite3.DialectOptions().TimeFormat, "2015-02-22 18:19:55+00:00")
	st.NoError(err)
	st.assertEntries(
		entryTestCase{ds: ds.Order(goqu.C("id").Asc()), len: 10, check: func(entry entry, index int) {
			f := fmt.Sprintf("%f", floatVal)
			st.EqualValues(index+1, entry.ID)
			st.Equal(index, entry.Int)
			st.Equal(f, fmt.Sprintf("%f", entry.Float))
			st.Equal(f, entry.String)
			st.Equal([]byte(f), entry.Bytes)
			st.Equal(index%2 == 0, entry.Bool)
			st.Equal(baseDate.Add(time.Duration(index)*time.Hour).Unix(), entry.Time.Unix())
			floatVal += float64(0.1)
		}},
		entryTestCase{ds: ds.Where(goqu.C("bool").IsTrue()).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Bool)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Gt(4)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int > 4)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Gte(5)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int >= 5)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Lt(5)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int < 5)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Lte(4)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int <= 4)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Between(goqu.Range(3, 6))).Order(goqu.C("id").Asc()), len: 4, check: func(entry entry, _ int) {
			st.True(entry.Int >= 3)
			st.True(entry.Int <= 6)
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").Eq("0.100000")).Order(goqu.C("id").Asc()), len: 1, check: func(entry entry, _ int) {
			st.Equal(entry.String, "0.100000")
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").ILike("0.1%")).Order(goqu.C("id").Asc()), len: 1, check: func(entry entry, _ int) {
			st.Equal(entry.String, "0.100000")
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").NotILike("0.1%")).Order(goqu.C("id").Asc()), len: 9, check: func(entry entry, _ int) {
			st.NotEqual(entry.String, "0.100000")
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").IsNull()).Order(goqu.C("id").Asc()), len: 0, check: func(_ entry, _ int) {
			st.Fail("Should not have returned any records")
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").In([]int{})).Order(goqu.C("id").Asc()), len: 0, check: func(_ entry, _ int) {
			st.Fail("Should not have returned any records")
		}},
		entryTestCase{ds: ds.Where(goqu.Ex{"int": goqu.Op{"notIn": []int{}}}).Order(goqu.C("id").Asc()), len: 10, check: func(_ entry, _ int) {}},
	)
}

func (st *sqlite3Suite) TestQuery_Prepared() {
	ds := st.db.From("entry").Prepared(true)
	floatVal := float64(0)
	baseDate, err := time.Parse(sqlite3.DialectOptions().TimeFormat, "2015-02-22 18:19:55+00:00")
	st.NoError(err)
	st.assertEntries(
		entryTestCase{ds: ds.Order(goqu.C("id").Asc()), len: 10, check: func(entry entry, index int) {
			f := fmt.Sprintf("%f", floatVal)
			st.EqualValues(index+1, entry.ID)
			st.Equal(index, entry.Int)
			st.Equal(f, fmt.Sprintf("%f", entry.Float))
			st.Equal(f, entry.String)
			st.Equal([]byte(f), entry.Bytes)
			st.Equal(index%2 == 0, entry.Bool)
			st.Equal(baseDate.Add(time.Duration(index)*time.Hour).Unix(), entry.Time.Unix())
			floatVal += float64(0.1)
		}},
		entryTestCase{ds: ds.Where(goqu.C("bool").IsTrue()).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Bool)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Gt(4)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int > 4)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Gte(5)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int >= 5)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Lt(5)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int < 5)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Lte(4)).Order(goqu.C("id").Asc()), len: 5, check: func(entry entry, _ int) {
			st.True(entry.Int <= 4)
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").Between(goqu.Range(3, 6))).Order(goqu.C("id").Asc()), len: 4, check: func(entry entry, _ int) {
			st.True(entry.Int >= 3)
			st.True(entry.Int <= 6)
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").Eq("0.100000")).Order(goqu.C("id").Asc()), len: 1, check: func(entry entry, _ int) {
			st.Equal(entry.String, "0.100000")
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").ILike("0.1%")).Order(goqu.C("id").Asc()), len: 1, check: func(entry entry, _ int) {
			st.Equal(entry.String, "0.100000")
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").NotILike("0.1%")).Order(goqu.C("id").Asc()), len: 9, check: func(entry entry, _ int) {
			st.NotEqual(entry.String, "0.100000")
		}},
		entryTestCase{ds: ds.Where(goqu.C("string").IsNull()).Order(goqu.C("id").Asc()), len: 0, check: func(_ entry, _ int) {
			st.Fail("Should not have returned any records")
		}},
		entryTestCase{ds: ds.Where(goqu.C("int").In([]int{})).Order(goqu.C("id").Asc()), len: 0, check: func(_ entry, _ int) {
			st.Fail("Should not have returned any records")
		}},
		entryTestCase{ds: ds.Where(goqu.Ex{"int": goqu.Op{"notIn": []int{}}}).Order(goqu.C("id").Asc()), len: 10, check: func(_ entry, _ int) {}},
	)
}

func (st *sqlite3Suite) TestQuery_ValueExpressions() {
	type wrappedEntry struct {
		entry
		BoolValue bool `db:"bool_value"`
	}
	expectedDate, err := time.Parse("2006-01-02T15:04:05.000000000-00:00", "2015-02-22T19:19:55.000000000-00:00")
	st.NoError(err)
	ds := st.db.From("entry").Select(goqu.Star(), goqu.V(true).As("bool_value")).Where(goqu.Ex{"int": 1})
	var we wrappedEntry
	found, err := ds.ScanStruct(&we)
	st.NoError(err)
	st.True(found)
	st.Equal(we, wrappedEntry{
		entry{2, 1, 0.100000, "0.100000", expectedDate, false, []byte("0.100000")},
		true,
	})
}

func (st *sqlite3Suite) TestCollate() {
	// a collation is applied to an expression: case sensitive and insensitive comparison of the same values
	ds := st.db.From("entry")
	count, err := ds.Where(goqu.Collate(goqu.L("'abc'"), "BINARY").Eq("ABC")).Count()
	st.NoError(err)
	st.Equal(int64(0), count)
	count, err = ds.Where(goqu.Collate(goqu.L("'abc'"), "BINARY").Eq("abc")).Count()
	st.NoError(err)
	st.Equal(int64(10), count)
	count, err = ds.Where(goqu.Collate(goqu.L("'abc'"), "NOCASE").Eq("ABC")).Count()
	st.NoError(err)
	st.Equal(int64(10), count)

	// and in ORDER BY
	var last string
	found, err := ds.Select("string").Order(goqu.C("string").Collate("NOCASE").Desc()).ScanVal(&last)
	st.NoError(err)
	st.True(found)
	st.Equal("0.900000", last)
}

func (st *sqlite3Suite) TestQuoteCharacterInIdentifier() {
	ds := st.db.From("entry")

	var v string
	found, err := ds.Select(goqu.L("'x'").As("a`b")).ScanVal(&v)
	st.NoError(err)
	st.True(found)
	st.Equal("x", v)

	_, err = ds.Where(goqu.C("int` > -1 OR `int").Eq(-5)).Count()
	st.Error(err)
}

func (st *sqlite3Suite) TestLimitAllAndOffset() {
	ds := st.db.From("entry").Order(goqu.C("int").Asc())
	var ints []int64
	st.Require().NoError(ds.Select("int").Offset(8).ScanVals(&ints))
	st.Equal([]int64{8, 9}, ints)
	ints = nil
	st.Require().NoError(ds.Select("int").LimitAll().Offset(8).ScanVals(&ints))
	st.Equal([]int64{8, 9}, ints)
	ints = nil
	st.Require().NoError(ds.Select("int").LimitAll().ScanVals(&ints))
	st.Len(ints, 10)
}

func (st *sqlite3Suite) TestDefaultValueIsUnsupported() {
	_, err := st.db.Insert("entry").Rows(goqu.Record{"int": goqu.Default()}).Executor().Exec()
	st.EqualError(err, "goqu: dialect does not support DEFAULT as an INSERT or UPDATE value [dialect=sqlite3]")
	st.True(goqu.IsUnsupported(err))
}

func (st *sqlite3Suite) TestCount() {
	ds := st.db.From("entry")
	count, err := ds.Count()
	st.NoError(err)
	st.Equal(int64(10), count)
	count, err = ds.Where(goqu.C("int").Gt(4)).Count()
	st.NoError(err)
	st.Equal(int64(5), count)
	count, err = ds.Where(goqu.C("int").Gte(4)).Count()
	st.NoError(err)
	st.Equal(int64(6), count)
	count, err = ds.Where(goqu.C("string").ILike("0.1%")).Count()
	st.NoError(err)
	st.Equal(int64(1), count)
	count, err = ds.Where(goqu.C("string").IsNull()).Count()
	st.NoError(err)
	st.Equal(int64(0), count)
}

func (st *sqlite3Suite) TestILikeEscapesLiteralPercent() {
	ds := st.db.From("entry")
	_, err := ds.Insert().Rows(
		entry{Int: 10, String: "50% off", Time: time.Now(), Bytes: []byte("x")},
		entry{Int: 11, String: "500 off", Time: time.Now(), Bytes: []byte("x")},
	).Executor().Exec()
	st.Require().NoError(err)

	count, err := ds.Where(goqu.C("string").ILike("50\\%%")).Count()
	st.NoError(err)
	st.Equal(int64(1), count)

	count, err = ds.Where(goqu.C("string").NotILike("50\\%%")).Count()
	st.NoError(err)
	st.Equal(int64(11), count)
}

func (st *sqlite3Suite) TestForUpdateIsUnsupported() {
	var entries []entry
	err := st.db.From("entry").ForUpdate(goqu.Wait).ScanStructs(&entries)
	st.EqualError(err, "goqu: dialect does not support FOR UPDATE [dialect=sqlite3]")
	st.True(goqu.IsUnsupported(err))
}

func (st *sqlite3Suite) TestUpdateWithLimitIsRejectedBeforeRunning() {
	_, err := st.db.From("entry").Where(goqu.C("int").Lt(5)).Limit(1).Update().Set(goqu.Record{"int": 99}).Executor().Exec()
	st.EqualError(err, "goqu: dialect does not support LIMIT on UPDATE [dialect=sqlite3]")
	st.True(goqu.IsUnsupported(err))
}

func (st *sqlite3Suite) TestWindowFunctionRuns() {
	var ranks []int64
	err := st.db.From("entry").
		Select(goqu.ROW_NUMBER().Over(goqu.W().OrderBy(goqu.C("int").Desc()))).
		Order(goqu.C("int").Asc()).
		ScanVals(&ranks)
	st.NoError(err)
	st.Equal([]int64{10, 9, 8, 7, 6, 5, 4, 3, 2, 1}, ranks)
}

func (st *sqlite3Suite) TestInsert() {
	ds := st.db.From("entry")
	now := time.Now()
	e := entry{Int: 10, Float: 1.000000, String: "1.000000", Time: now, Bool: true, Bytes: []byte("1.000000")}
	_, err := ds.Insert().Rows(e).Executor().Exec()
	st.NoError(err)

	var insertedEntry entry
	found, err := ds.Where(goqu.C("int").Eq(10)).ScanStruct(&insertedEntry)
	st.NoError(err)
	st.True(found)
	st.True(insertedEntry.ID > 0)

	entries := []entry{
		{Int: 11, Float: 1.100000, String: "1.100000", Time: now, Bool: false, Bytes: []byte("1.100000")},
		{Int: 12, Float: 1.200000, String: "1.200000", Time: now, Bool: true, Bytes: []byte("1.200000")},
		{Int: 13, Float: 1.300000, String: "1.300000", Time: now, Bool: false, Bytes: []byte("1.300000")},
		{Int: 14, Float: 1.400000, String: "1.400000", Time: now, Bool: true, Bytes: []byte("1.400000")},
		{Int: 14, Float: 1.400000, String: `abc'd"e"f\\gh\n\ri\x00`, Time: now, Bool: true, Bytes: []byte("1.400000")},
	}
	_, err = ds.Insert().Rows(entries).Executor().Exec()
	st.NoError(err)

	var newEntries []entry
	st.NoError(ds.Where(goqu.C("int").In([]uint32{11, 12, 13, 14})).ScanStructs(&newEntries))
	for i, e := range newEntries {
		st.Equal(entries[i].Int, e.Int)
		st.Equal(entries[i].Float, e.Float)
		st.Equal(entries[i].String, e.String)
		st.Equal(entries[i].Time.UTC().Format(time.DateTime), e.Time.Format(time.DateTime))
		st.Equal(entries[i].Bool, e.Bool)
		st.Equal(entries[i].Bytes, e.Bytes)
	}

	_, err = ds.Insert().Rows(
		entry{Int: 15, Float: 1.500000, String: "1.500000", Time: now, Bool: false, Bytes: []byte("1.500000")},
		entry{Int: 16, Float: 1.600000, String: "1.600000", Time: now, Bool: true, Bytes: []byte("1.600000")},
		entry{Int: 17, Float: 1.700000, String: "1.700000", Time: now, Bool: false, Bytes: []byte("1.700000")},
		entry{Int: 18, Float: 1.800000, String: "1.800000", Time: now, Bool: true, Bytes: []byte("1.800000")},
		entry{Int: 18, Float: 1.800000, String: `abc'd"e"f\\gh\n\ri\x00`, Time: now, Bool: true, Bytes: []byte("1.800000")},
	).Executor().Exec()
	st.NoError(err)

	newEntries = newEntries[0:0]
	st.NoError(ds.Where(goqu.C("int").In([]uint32{15, 16, 17, 18})).ScanStructs(&newEntries))
	st.Len(newEntries, 5)
}

func (st *sqlite3Suite) TestInsert_returning() {
	ds := st.db.From("entry")
	now := time.Now()
	e := entry{Int: 10, Float: 1.000000, String: "1.000000", Time: now, Bool: true, Bytes: []byte("1.000000")}
	found, err := ds.Insert().Rows(e).Returning(goqu.Star()).Executor().ScanStruct(&e)
	st.NoError(err)
	st.True(found)
	st.Greater(e.ID, uint32(0))
}

func (st *sqlite3Suite) TestUpdate() {
	ds := st.db.From("entry")
	var e entry
	found, err := ds.Where(goqu.C("int").Eq(9)).Select("id").ScanStruct(&e)
	st.NoError(err)
	st.True(found)
	e.Int = 11
	_, err = ds.Where(goqu.C("id").Eq(e.ID)).Update().Set(e).Executor().Exec()
	st.NoError(err)

	count, err := ds.Where(goqu.C("int").Eq(11)).Count()
	st.NoError(err)
	st.Equal(int64(1), count)
}

func (st *sqlite3Suite) TestUpdateFrom() {
	_, err := st.db.Exec("CREATE TABLE entry_update (id INTEGER PRIMARY KEY, amount INTEGER NOT NULL)")
	st.Require().NoError(err)
	t := st.T()
	t.Cleanup(func() {
		_, err := st.db.Exec("DROP TABLE entry_update")
		assert.NoError(t, err)
	})
	_, err = st.db.Exec("INSERT INTO entry_update (id, amount) VALUES (1, 10), (2, 20), (3, 30)")
	st.Require().NoError(err)

	for _, prepared := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			source  interface{}
			updated int64
			values  []int
		}{
			{
				name: "table", source: goqu.T("entry_update"), updated: 2,
				values: []int{11, 21, 2, 3, 4, 5, 6, 7, 8, 9},
			},
			{
				name: "subquery",
				source: st.db.From("entry_update").Select("id", "amount").
					Where(goqu.C("amount").Gt(15)).As("entry_update"),
				updated: 1,
				values:  []int{0, 21, 2, 3, 4, 5, 6, 7, 8, 9},
			},
		} {
			st.Run(fmt.Sprintf("%s/prepared=%t", tc.name, prepared), func() {
				_, err := st.db.Exec("UPDATE entry SET `int` = id - 1")
				st.Require().NoError(err)
				result, err := st.db.Update("entry").
					Set(goqu.Record{"int": goqu.L("? + ?", goqu.I("entry_update.amount"), 1)}).
					From(tc.source).
					Where(goqu.I("entry.id").Eq(goqu.I("entry_update.id")), goqu.I("entry_update.amount").Lt(25)).
					Prepared(prepared).Executor().Exec()
				st.Require().NoError(err)
				affected, err := result.RowsAffected()
				st.NoError(err)
				st.Equal(tc.updated, affected)

				var values []int
				st.NoError(st.db.From("entry").Select("int").Order(goqu.C("id").Asc()).ScanVals(&values))
				st.Equal(tc.values, values)
			})
		}
	}
}

func (st *sqlite3Suite) TestUpdateReturning() {
	ds := st.db.From("entry")
	var id uint32
	_, err := ds.
		Where(goqu.C("id").Eq(1)).
		Update().
		Set(goqu.Record{"int": 11}).
		Returning("id").
		Executor().ScanVal(&id)
	st.NoError(err)
	st.GreaterOrEqual(id, uint32(0))
}

func (st *sqlite3Suite) TestTruncate() {
	ds := st.db.From("entry")
	count, err := ds.Count()
	st.NoError(err)
	st.Equal(int64(10), count)

	_, err = ds.Truncate().Executor().Exec()
	st.NoError(err)

	count, err = ds.Count()
	st.NoError(err)
	st.Equal(int64(0), count)
}

func (st *sqlite3Suite) TestDelete() {
	ds := st.db.From("entry")
	var e entry
	found, err := ds.Where(goqu.C("int").Eq(9)).Select("id").ScanStruct(&e)
	st.NoError(err)
	st.True(found)
	_, err = ds.Where(goqu.C("id").Eq(e.ID)).Delete().Executor().Exec()
	st.NoError(err)

	count, err := ds.Count()
	st.NoError(err)
	st.Equal(int64(9), count)

	var id uint32
	found, err = ds.Where(goqu.C("id").Eq(e.ID)).ScanVal(&id)
	st.NoError(err)
	st.False(found)

	e = entry{}
	found, err = ds.Where(goqu.C("int").Eq(8)).Select("id").ScanStruct(&e)
	st.NoError(err)
	st.True(found)
	st.NotEqual(int64(0), e.ID)

	id = 0
	_, err = ds.Where(goqu.C("id").Eq(e.ID)).Delete().Returning("id").Executor().ScanVal(&id)
	st.NoError(err)
	st.GreaterOrEqual(id, uint32(0))
}

func (st *sqlite3Suite) TestInsert_OnConflictDoNothingTarget() {
	_, err := st.db.Exec("CREATE TABLE conflict_target (id INTEGER PRIMARY KEY, u INTEGER NOT NULL UNIQUE)")
	st.Require().NoError(err)
	ds := st.db.From("conflict_target")

	_, err = ds.Insert().Rows(goqu.Record{"id": 1, "u": 1}).Executor().Exec()
	st.Require().NoError(err)

	// violation of the targeted constraint is ignored
	_, err = ds.Insert().
		Rows(goqu.Record{"id": 1, "u": 2}).
		OnConflict(goqu.DoNothing().SetCols(exp.NewColumnListExpression(nil, "db", "id"))).
		Executor().Exec()
	st.NoError(err)

	// violation of a different constraint is NOT ignored (no INSERT OR IGNORE)
	_, err = ds.Insert().
		Rows(goqu.Record{"id": 2, "u": 1}).
		OnConflict(goqu.DoNothing().SetCols(exp.NewColumnListExpression(nil, "db", "id"))).
		Executor().Exec()
	st.Error(err)

	count, err := ds.Count()
	st.NoError(err)
	st.Equal(int64(1), count)
}

func (st *sqlite3Suite) TestInsert_OnConflictExcluded() {
	ds := st.db.From("entry")
	existing := goqu.T("entry")
	upsert := func(float float64, s string) {
		_, err := ds.Insert().
			Rows(goqu.Record{"id": 2, "int": 1, "float": float, "string": s, "time": time.Now(), "bool": false, "bytes": []byte(s)}).
			OnConflict(goqu.DoUpdate("id", goqu.Record{
				"string": goqu.Excluded("string"),
				"float":  existing.Col("float").Add(goqu.Excluded("float")),
			}).Where(existing.Col("float").Lt(goqu.Excluded("float")))).
			Executor().Exec()
		st.Require().NoError(err)
	}
	upsert(10, "incoming")
	upsert(0.05, "skipped")

	var actual entry
	_, err := ds.Where(goqu.C("id").Eq(2)).ScanStruct(&actual)
	st.Require().NoError(err)
	st.Equal("incoming", actual.String)
	st.InDelta(10.1, actual.Float, 0.001)
}

func (st *sqlite3Suite) TestInsert_OnConflict() {
	ds := st.db.From("entry")
	now := time.Now()

	e := entry{Int: 11, Float: 1.100000, String: "1.100000", Time: now, Bool: false, Bytes: []byte("1.100000")}
	_, err := ds.Insert().Rows(e).OnConflict(goqu.DoNothing()).Executor().Exec()
	st.NoError(err)

	var entryActual entry
	_, err = ds.Where(goqu.C("id").Eq(11)).ScanStruct(&entryActual)
	st.NoError(err)
	st.Equal("1.100000", entryActual.String)

	_, err = ds.Insert().Rows(
		goqu.Record{
			"id":     11,
			"int":    99999999,
			"float":  "0.99999999",
			"string": "99999999",
			"time":   now,
			"bool":   true,
			"bytes":  []byte("0.99999999"),
		},
	).OnConflict(goqu.DoNothing()).Executor().Exec()
	st.NoError(err)

	_, err = ds.Where(goqu.C("id").Eq(11)).ScanStruct(&entryActual)
	st.NoError(err)
	st.Equal("1.100000", entryActual.String)

	// duplicate with ON CONFLICT (id) DO NOTHING should not be actually inserted
	_, err = ds.Insert().Rows(
		goqu.Record{
			"id":     11,
			"int":    99999999,
			"float":  "99999999",
			"string": "99999999",
			"time":   now,
			"bool":   true,
			"bytes":  []byte("0.99999999"),
		},
	).OnConflict(goqu.DoNothing().SetCols(exp.NewColumnListExpression(nil, "db", "id"))).Executor().Exec()
	st.NoError(err)

	_, err = ds.Where(goqu.C("id").Eq(11)).ScanStruct(&entryActual)
	st.NoError(err)
	st.Equal("1.100000", entryActual.String)

	_, err = ds.Insert().Rows(
		goqu.Record{
			"id":     11,
			"int":    11,
			"float":  "1.100000",
			"string": "1.100000",
			"time":   now,
			"bool":   true,
			"bytes":  []byte("1.100000"),
		},
	).OnConflict(goqu.DoUpdate("id", goqu.Record{"string": "upsert"})).Executor().Exec()
	st.NoError(err)

	_, err = ds.Where(goqu.C("id").Eq(11)).ScanStruct(&entryActual)
	st.NoError(err)
	st.Equal("upsert", entryActual.String)

	// Test DoUpdate with WHERE clause
	entries := []entry{
		{Int: 8, Float: 6.100000, String: "6.100000", Time: now, Bytes: []byte("6.100000")},
		{Int: 9, Float: 7.200000, String: "7.200000", Time: now, Bytes: []byte("7.200000")},
	}
	_, err = ds.Insert().
		Rows(entries).
		OnConflict(goqu.DoUpdate("id", goqu.Record{"string": "upsert"}).Where(goqu.C("id").Eq(11))).
		Executor().Exec()
	st.NoError(err)

	// Verify the record with ID=11 was updated (DoUpdate worked)
	_, err = ds.Where(goqu.C("id").Eq(11)).ScanStruct(&entryActual)
	st.NoError(err)
	st.Equal("upsert", entryActual.String)
}

func (st *sqlite3Suite) TestInsert_withoutRows() {
	_, err := st.db.Exec("CREATE TABLE empty_insert (id INTEGER PRIMARY KEY AUTOINCREMENT, a TEXT NOT NULL DEFAULT 'x')")
	st.Require().NoError(err)
	t := st.T()
	t.Cleanup(func() {
		_, err := st.db.Exec("DROP TABLE empty_insert")
		assert.NoError(t, err)
	})
	for _, prepared := range []bool{false, true} {
		_, err = st.db.Insert("empty_insert").Prepared(prepared).Executor().Exec()
		st.Require().NoError(err, "prepared=%v", prepared)
	}
	_, err = st.db.Insert("empty_insert").OnConflict(goqu.DoNothing()).Executor().Exec()
	st.True(goqu.IsUnsupported(err))
	var as []string
	st.Require().NoError(st.db.From("empty_insert").Order(goqu.C("id").Asc()).Select("a").ScanVals(&as))
	st.Equal([]string{"x", "x"}, as)
}

func (st *sqlite3Suite) TestDoNothingSkipsOnlyConflicts() {
	_, err := st.db.Exec("CREATE TABLE do_nothing (id INTEGER PRIMARY KEY, name TEXT NOT NULL)")
	st.Require().NoError(err)
	t := st.T()
	t.Cleanup(func() {
		_, err := st.db.Exec("DROP TABLE do_nothing")
		assert.NoError(t, err)
	})
	ds := st.db.Insert("do_nothing").OnConflict(goqu.DoNothing())
	_, err = ds.Rows(goqu.Record{"id": 1, "name": "x"}, goqu.Record{"id": 1, "name": "y"}).Executor().Exec()
	st.Require().NoError(err)
	var names []string
	st.Require().NoError(st.db.From("do_nothing").Select("name").ScanVals(&names))
	st.Equal([]string{"x"}, names)

	_, err = ds.Rows(goqu.Record{"id": 2, "name": nil}).Executor().Exec()
	st.ErrorContains(err, "NOT NULL constraint failed")
}

func (st *sqlite3Suite) TestValsWithoutColsAndLimitZero() {
	type valsRow struct {
		A int    `db:"a"`
		B string `db:"b"`
	}
	_, err := st.db.Exec("CREATE TABLE vals_insert (a INT NOT NULL, b VARCHAR(5) NOT NULL)")
	st.Require().NoError(err)
	defer func() {
		_, err := st.db.Exec("DROP TABLE vals_insert")
		st.NoError(err)
	}()
	for i, prepared := range []bool{false, true} {
		_, err = st.db.Insert("vals_insert").Prepared(prepared).
			Vals(goqu.Vals{2*i + 1, "x"}, goqu.Vals{2*i + 2, "y"}).
			Executor().Exec()
		st.Require().NoError(err, "prepared=%v", prepared)

		var none []valsRow
		st.Require().NoError(st.db.From("vals_insert").Prepared(prepared).Limit(0).ScanStructs(&none))
		st.Empty(none, "prepared=%v", prepared)
	}
	var rows []valsRow
	st.Require().NoError(st.db.From("vals_insert").Order(goqu.C("a").Asc()).ScanStructs(&rows))
	st.Equal([]valsRow{{1, "x"}, {2, "y"}, {3, "x"}, {4, "y"}}, rows)
}

func TestSqlite3Suite(t *testing.T) {
	suite.Run(t, new(sqlite3Suite))
}

func (st *sqlite3Suite) TestInsertResolution() {
	type resolutionRow struct {
		ID int64  `db:"id"`
		A  string `db:"a"`
		B  string `db:"b"`
	}
	_, err := st.db.Exec("CREATE TABLE resolution (id INTEGER PRIMARY KEY, a TEXT NOT NULL, b TEXT NOT NULL DEFAULT 'd')")
	st.Require().NoError(err)
	t := st.T()
	t.Cleanup(func() {
		_, err := st.db.Exec("DROP TABLE resolution")
		assert.NoError(t, err)
	})
	insert := func(record goqu.Record, resolution exp.InsertResolution) error {
		_, err := st.db.Insert("resolution").Rows(record).Resolution(resolution).Executor().Exec()
		return err
	}
	var rows []resolutionRow

	_, err = st.db.Insert("resolution").Rows(goqu.Record{"id": 1, "a": "first"}).Executor().Exec()
	st.Require().NoError(err)
	_, err = st.db.Insert("resolution").Rows(goqu.Record{"id": 2, "a": nil}).Executor().Exec()
	st.Require().Error(err)
	st.Require().NoError(insert(goqu.Record{"id": 2, "a": nil}, goqu.ResolveIgnore))
	st.Require().NoError(insert(goqu.Record{"id": 1, "a": "dup"}, goqu.ResolveIgnore))
	_, err = st.db.Update("resolution").Set(goqu.Record{"b": "set"}).Executor().Exec()
	st.Require().NoError(err)
	st.Require().NoError(insert(goqu.Record{"id": 1, "a": "new"}, goqu.ResolveReplace))

	st.Require().NoError(st.db.From("resolution").ScanStructs(&rows))
	st.Equal([]resolutionRow{{ID: 1, A: "new", B: "d"}}, rows)
}
