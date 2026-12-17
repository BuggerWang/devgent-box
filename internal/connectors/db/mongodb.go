package dbconn

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	mongoopts "go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/BuggerWang/devgent-box/internal/store"
)

type mongoDriver struct {
	pools *connPoolHub
}

func (d mongoDriver) Ping(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (string, error) {
	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return "", err
	}
	defer release()
	if err := client.Ping(ctx, nil); err != nil {
		return "", err
	}
	var info bson.M
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "buildInfo", Value: 1}}).Decode(&info); err == nil {
		if ver, _ := info["version"].(string); ver != "" {
			return "MongoDB " + ver, nil
		}
	}
	return "MongoDB", nil
}

func (d mongoDriver) ListDatabases(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	names, err := client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		if def := DefaultDatabaseFor(cfg); def != "" {
			return []string{def}, nil
		}
		return nil, err
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		if n == "local" || n == "config" {
			continue
		}
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

func (d mongoDriver) ListSchemas(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) ([]string, error) {
	return d.ListDatabases(ctx, cfg, dialer)
}

func (d mongoDriver) ListTables(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string) ([]TableInfo, error) {
	targetDB := strings.TrimSpace(schema)
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}
	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()
	mdb := client.Database(targetDB)
	names, err := mdb.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	if len(names) > 300 {
		names = names[:300]
	}
	out := make([]TableInfo, 0, len(names))
	for _, col := range names {
		if strings.HasPrefix(col, "system.") {
			continue
		}
		cnt, _ := mdb.Collection(col).EstimatedDocumentCount(ctx)
		out = append(out, TableInfo{
			Schema: targetDB,
			Name:   col,
			Rows:   cnt,
		})
	}
	return out, nil
}

func (d mongoDriver) DescribeTable(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, table string) ([]ColumnInfo, error) {
	targetDB := strings.TrimSpace(schema)
	colName := strings.TrimSpace(table)
	if s, t, ok := strings.Cut(colName, "."); ok {
		targetDB, colName = s, t
	}
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}
	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return nil, err
	}
	defer release()

	cur, err := client.Database(targetDB).Collection(colName).Find(ctx, bson.D{}, mongoopts.Find().SetLimit(15))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	type fieldStat struct {
		types map[string]bool
		count int
	}
	stats := map[string]*fieldStat{}
	docCount := 0
	for cur.Next(ctx) {
		var doc bson.M
		if cur.Decode(&doc) != nil {
			continue
		}
		docCount++
		for k, v := range doc {
			fs, ok := stats[k]
			if !ok {
				fs = &fieldStat{types: map[string]bool{}}
				stats[k] = fs
			}
			fs.count++
			fs.types[mongoValueTypeName(v)] = true
		}
	}
	if docCount == 0 {
		return []ColumnInfo{{Name: "_id", Type: "objectId", PrimaryKey: true, Nullable: false, Comment: "集合为空，尚未采样到文档字段"}}, nil
	}

	keys := make([]string, 0, len(stats))
	for k := range stats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i] == "_id" {
			return true
		}
		if keys[j] == "_id" {
			return false
		}
		return keys[i] < keys[j]
	})

	out := make([]ColumnInfo, 0, len(keys))
	for _, k := range keys {
		fs := stats[k]
		tlist := make([]string, 0, len(fs.types))
		for t := range fs.types {
			tlist = append(tlist, t)
		}
		sort.Strings(tlist)
		out = append(out, ColumnInfo{
			Name:       k,
			Type:       strings.Join(tlist, " | "),
			PrimaryKey: k == "_id",
			Nullable:   fs.count < docCount,
			Comment:    fmt.Sprintf("采样出现 %d/%d", fs.count, docCount),
		})
	}
	return out, nil
}

func mongoValueTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bson.ObjectID:
		return "objectId"
	case string:
		return "string"
	case bool:
		return "bool"
	case int32, int:
		return "int32"
	case int64:
		return "int64"
	case float64, float32:
		return "double"
	case bson.DateTime, time.Time:
		return "date"
	case bson.A, []any:
		return "array"
	case bson.M, bson.D, map[string]any:
		return "document"
	default:
		return fmt.Sprintf("%T", v)
	}
}

func formatMongoCell(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bson.ObjectID:
		return x.Hex()
	case bson.DateTime:
		return x.Time().UTC().Format("2006-01-02 15:04:05")
	case time.Time:
		return x.UTC().Format("2006-01-02 15:04:05")
	case string, bool, int, int32, int64, float64, float32:
		return x
	default:
		b, err := bson.MarshalExtJSON(x, false, false)
		if err == nil {
			return string(b)
		}
		jb, _ := json.Marshal(x)
		return string(jb)
	}
}

func (d mongoDriver) QueryReadOnly(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeJSON string) (QueryResult, error) {
	start := time.Now()
	targetDB := strings.TrimSpace(schema)
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}

	var spec struct {
		Collection string         `json:"collection"`
		Op         string         `json:"op"`
		Filter     map[string]any `json:"filter"`
		Projection map[string]any `json:"projection"`
		Sort       map[string]any `json:"sort"`
		Pipeline   []any          `json:"pipeline"`
		Limit      int64          `json:"limit"`
	}
	if err := json.Unmarshal([]byte(safeJSON), &spec); err != nil {
		return QueryResult{}, fmt.Errorf("decode MongoDB query spec: %w", err)
	}
	maxLim := int64(cfg.MaxRows)
	if maxLim <= 0 {
		maxLim = 200
	}
	if spec.Limit <= 0 || spec.Limit > maxLim {
		spec.Limit = maxLim
	}

	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return QueryResult{}, err
	}
	defer release()
	col := client.Database(targetDB).Collection(spec.Collection)

	if strings.EqualFold(spec.Op, "count") {
		filter := any(bson.D{})
		if len(spec.Filter) > 0 {
			filter = spec.Filter
		}
		cnt, err := col.CountDocuments(ctx, filter)
		if err != nil {
			return QueryResult{}, err
		}
		return QueryResult{
			Columns:     []string{"collection", "count"},
			Rows:        [][]any{{spec.Collection, cnt}},
			RowCount:    1,
			DurationMs:  time.Since(start).Milliseconds(),
			ExecutedSQL: safeJSON,
		}, nil
	}

	var cur *mongo.Cursor
	if len(spec.Pipeline) > 0 || strings.EqualFold(spec.Op, "aggregate") {
		pipe := append([]any(nil), spec.Pipeline...)
		pipe = append(pipe, bson.M{"$limit": spec.Limit})
		cur, err = col.Aggregate(ctx, pipe)
	} else {
		filter := any(bson.D{})
		if len(spec.Filter) > 0 {
			filter = spec.Filter
		}
		fopts := mongoopts.Find().SetLimit(spec.Limit)
		if len(spec.Projection) > 0 {
			fopts.SetProjection(spec.Projection)
		}
		if len(spec.Sort) > 0 {
			fopts.SetSort(spec.Sort)
		}
		cur, err = col.Find(ctx, filter, fopts)
	}
	if err != nil {
		return QueryResult{}, err
	}
	defer cur.Close(ctx)

	var docs []bson.M
	colSet := map[string]bool{}
	for cur.Next(ctx) {
		var doc bson.M
		if err := cur.Decode(&doc); err != nil {
			return QueryResult{}, err
		}
		for k := range doc {
			colSet[k] = true
		}
		docs = append(docs, doc)
		if int64(len(docs)) >= maxLim {
			break
		}
	}
	if err := cur.Err(); err != nil {
		return QueryResult{}, err
	}

	cols := make([]string, 0, len(colSet))
	for k := range colSet {
		cols = append(cols, k)
	}
	sort.Slice(cols, func(i, j int) bool {
		if cols[i] == "_id" {
			return true
		}
		if cols[j] == "_id" {
			return false
		}
		return cols[i] < cols[j]
	})

	rows := make([][]any, 0, len(docs))
	for _, doc := range docs {
		row := make([]any, len(cols))
		for ci, cn := range cols {
			row[ci] = formatMongoCell(doc[cn])
		}
		rows = append(rows, row)
	}

	return QueryResult{
		Columns:     cols,
		Rows:        rows,
		RowCount:    len(rows),
		DurationMs:  time.Since(start).Milliseconds(),
		ExecutedSQL: safeJSON,
	}, nil
}

func (d mongoDriver) ExecuteWriteBatch(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema string, safeOps []string) (ExecResult, error) {
	if len(safeOps) > 1 {
		return ExecResult{}, fmt.Errorf("MongoDB atomic multi-statement batches require replica-set sessions; execute 1 JSON write operation per call")
	}
	start := time.Now()
	targetDB := strings.TrimSpace(schema)
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}

	var spec struct {
		Collection string           `json:"collection"`
		Op         string           `json:"op"`
		Document   map[string]any   `json:"document"`
		Documents  []map[string]any `json:"documents"`
		Filter     map[string]any   `json:"filter"`
		Update     map[string]any   `json:"update"`
	}
	if err := json.Unmarshal([]byte(safeOps[0]), &spec); err != nil {
		return ExecResult{}, err
	}

	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return ExecResult{}, err
	}
	defer release()
	col := client.Database(targetDB).Collection(spec.Collection)

	var affected int64
	switch spec.Op {
	case "insertOne":
		if _, err := col.InsertOne(ctx, spec.Document); err != nil {
			return ExecResult{}, err
		}
		affected = 1
	case "insertMany":
		docs := make([]any, len(spec.Documents))
		for i, doc := range spec.Documents {
			docs[i] = doc
		}
		res, err := col.InsertMany(ctx, docs)
		if err != nil {
			return ExecResult{}, err
		}
		affected = int64(len(res.InsertedIDs))
	case "updateOne":
		res, err := col.UpdateOne(ctx, spec.Filter, spec.Update)
		if err != nil {
			return ExecResult{}, err
		}
		affected = res.ModifiedCount
	case "updateMany":
		res, err := col.UpdateMany(ctx, spec.Filter, spec.Update)
		if err != nil {
			return ExecResult{}, err
		}
		affected = res.ModifiedCount
	case "deleteOne":
		res, err := col.DeleteOne(ctx, spec.Filter)
		if err != nil {
			return ExecResult{}, err
		}
		affected = res.DeletedCount
	case "deleteMany":
		res, err := col.DeleteMany(ctx, spec.Filter)
		if err != nil {
			return ExecResult{}, err
		}
		affected = res.DeletedCount
	default:
		return ExecResult{}, fmt.Errorf("unsupported MongoDB write op %q", spec.Op)
	}

	return ExecResult{
		RowsAffected: affected,
		Committed:    true,
		DurationMs:   time.Since(start).Milliseconds(),
		ExecutedSQL:  safeOps[0],
	}, nil
}

func (d mongoDriver) Explain(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer, schema, safeJSON string) (string, error) {
	targetDB := strings.TrimSpace(schema)
	if targetDB == "" {
		targetDB = DefaultDatabaseFor(cfg)
	}
	var spec struct {
		Collection string         `json:"collection"`
		Filter     map[string]any `json:"filter"`
		Limit      int64          `json:"limit"`
	}
	if err := json.Unmarshal([]byte(safeJSON), &spec); err != nil {
		return "", err
	}
	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return "", err
	}
	defer release()

	findCmd := bson.D{{Key: "find", Value: spec.Collection}}
	if len(spec.Filter) > 0 {
		findCmd = append(findCmd, bson.E{Key: "filter", Value: spec.Filter})
	}
	if spec.Limit > 0 {
		findCmd = append(findCmd, bson.E{Key: "limit", Value: spec.Limit})
	}
	var raw bson.M
	err = client.Database(targetDB).RunCommand(ctx, bson.D{
		{Key: "explain", Value: findCmd},
		{Key: "verbosity", Value: "queryPlanner"},
	}).Decode(&raw)
	if err != nil {
		return "", err
	}
	b, _ := bson.MarshalExtJSONIndent(raw, false, false, "", "  ")
	return string(b), nil
}

func (d mongoDriver) Metrics(ctx context.Context, cfg *store.DatabaseConfig, dialer TunnelDialer) (DBMetricPoint, []SlowQuery, error) {
	client, release, err := d.pools.getMongo(cfg, dialer)
	if err != nil {
		return DBMetricPoint{}, nil, err
	}
	defer release()

	pt := DBMetricPoint{Timestamp: time.Now().Format("15:04:05"), MaxConns: 1000, CacheHitRatio: 100}
	var status bson.M
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "serverStatus", Value: 1}}).Decode(&status); err == nil {
		if conns, ok := status["connections"].(bson.M); ok {
			pt.ActiveConns = toInt(conns["current"])
			if avail := toInt(conns["available"]); avail > 0 {
				pt.MaxConns = pt.ActiveConns + avail
			}
		}
		if ops, ok := status["opcounters"].(bson.M); ok {
			pt.RawTxCount = int64(toInt(ops["query"]) + toInt(ops["insert"]) + toInt(ops["update"]) + toInt(ops["delete"]) + toInt(ops["command"]))
		}
	}
	var dbStats bson.M
	targetDB := DefaultDatabaseFor(cfg)
	if err := client.Database(targetDB).RunCommand(ctx, bson.D{{Key: "dbStats", Value: 1}}).Decode(&dbStats); err == nil {
		bytes := float64(toInt(dbStats["storageSize"]))
		if bytes <= 0 {
			bytes = float64(toInt(dbStats["dataSize"]))
		}
		if bytes > 0 {
			pt.SizeMB = float64(int((bytes/1024/1024)*10)) / 10
		}
	}
	return pt, []SlowQuery{}, nil
}

func toInt(v any) int {
	switch x := v.(type) {
	case int32:
		return int(x)
	case int64:
		return int(x)
	case float64:
		return int(x)
	case int:
		return x
	default:
		return 0
	}
}
