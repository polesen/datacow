// Package mcp serves datacow datasets as read-only MCP tools over stdio. It
// is a thin boundary over the core library: validation that belongs to the
// executor stays there, and this package only checks the shape of a tool
// call.
package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/polesen/datacow/internal/core/agent"
	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/render"
	"github.com/polesen/datacow/internal/core/schema"
)

const maxPageSize = 200

type tools struct {
	client         db.Client
	configDatasets []config.DatasetConfig
	datasource     string
	description    string
	schemaOnly     bool
	audit          AuditSink
}

// record sends one event to the audit sink when auditing is enabled. A nil
// sink means no auditing, and recording is always best-effort.
func (t *tools) record(e Event) {
	if t.audit != nil {
		t.audit.Record(e)
	}
}

// New returns an MCP server bound to client, serving the list_datasets,
// describe_dataset, and table_stats tools plus the embedded datacow skill.
// Outside schema-only mode it also serves query_dataset. In schema-only mode
// it states that row data is not available. version is
// reported as the server version and stamped into the skill. datasource and
// description state which datasource the tools serve and what it holds, and
// either may be empty. serverSummary is stated in the tool descriptions when
// non-empty; the caller passes only ServerInfo.Summary() output, so settings
// are never included. audit may be nil, which disables audit recording. An
// error is returned when the embedded skill fails to load or register.
func New(client db.Client, configDatasets []config.DatasetConfig, datasource, description, version string, schemaOnly bool, audit AuditSink, serverSummary string) (*sdkmcp.Server, error) {
	if version == "" {
		version = "dev"
	}
	t := &tools{client: client, configDatasets: configDatasets, datasource: datasource, description: description, schemaOnly: schemaOnly, audit: audit}
	identity := identitySentence(datasource, description, serverSummary)
	prefix := ""
	if identity != "" {
		prefix = identity + " "
	}
	schemaOnlyNote := ""
	acceptsList := "describe_dataset and query_dataset"
	describeIntro := "Describe one dataset by name before querying it. "
	sqlDescribeNote := "For a saved SQL dataset only column names are known and the catalog fields are null, because a query result has no key or indexes; its saved SQL is returned so its variables and filters are visible. "
	if schemaOnly {
		schemaOnlyNote = "Schema-only mode: row data is not available. "
		acceptsList = "describe_dataset and table_stats"
		describeIntro = "Describe one dataset by name. "
		sqlDescribeNote = "Describing a saved SQL dataset fails in this mode because it needs a probe query. "
	}
	capabilities := &sdkmcp.ServerCapabilities{}
	capabilities.AddExtension(skillsExtensionName, map[string]any{"directoryRead": true})
	server := sdkmcp.NewServer(&sdkmcp.Implementation{Name: "datacow", Version: version}, &sdkmcp.ServerOptions{
		Capabilities: capabilities,
		InitializedHandler: func(_ context.Context, req *sdkmcp.InitializedRequest) {
			e := Event{Event: "session_start"}
			if req != nil && req.Session != nil {
				if params := req.Session.InitializeParams(); params != nil {
					e.Protocol = params.ProtocolVersion
					if params.ClientInfo != nil {
						e.Client = params.ClientInfo.Name
						e.ClientVersion = params.ClientInfo.Version
					}
				}
			}
			t.record(e)
		},
	})
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "list_datasets",
		Description: prefix + schemaOnlyNote + "List every dataset available on this connection: auto-discovered tables and views, configured datasets, and saved perspectives. Call this first to discover what names " + acceptsList + " accept. Each entry gives the name, the kind (table, view, dataset, or perspective), and the backing table, which is empty when the dataset is its own table. An entry may also carry a per-dataset description to choose by.",
		Annotations: readOnlyAnnotations(),
	}, t.listDatasets)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "describe_dataset",
		Description: prefix + schemaOnlyNote + describeIntro + "Returns its columns with types and nullability, its primary key, indexes, outbound foreign keys, and the tables that reference it, plus its per-dataset description when one is known. " + sqlDescribeNote + "Use list_datasets to find a name.",
		Annotations: readOnlyAnnotations(),
	}, t.describeDataset)
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "table_stats",
		Description: prefix + "Report catalog statistics for one table-backed dataset by name. Returns the row estimate, byte sizes, description, last analyzed and vacuumed times, creation time, engine, and next auto-increment value. A field the driver cannot report is null. Views and saved SQL datasets have no statistics. Use list_datasets to find a name.",
		Annotations: readOnlyAnnotations(),
	}, t.tableStats)
	if !schemaOnly {
		sdkmcp.AddTool(server, &sdkmcp.Tool{
			Name:        "query_dataset",
			Description: prefix + "Query one dataset by name and return one page of rows. Describe the dataset first so filter, sort, and column names are valid. Filters take a column, an operator (=, like, >, <, >=, <=), and a value that is bound as a parameter, never interpolated. pageSize is capped at 200; 0 uses the executor default of 50. Saved SQL datasets may need params for their :variables, and a call with a variable still missing is an error rather than a prompt.",
			Annotations: readOnlyAnnotations(),
		}, t.queryDataset)
	}

	skill, err := agent.Load(version)
	if err != nil {
		return nil, err
	}
	if err := registerSkills(server, skill, t); err != nil {
		return nil, err
	}
	return server, nil
}

func identitySentence(datasource, description, summary string) string {
	desc := strings.TrimSpace(description)
	if desc != "" && !strings.HasSuffix(desc, ".") {
		desc += "."
	}
	var sentences []string
	switch {
	case datasource != "":
		sentence := fmt.Sprintf("Serves the %q datasource", datasource)
		if summary != "" {
			sentence += fmt.Sprintf(" (%s)", summary)
		}
		sentences = append(sentences, sentence+".")
	case summary != "":
		sentences = append(sentences, fmt.Sprintf("Serves %s.", summary))
	}
	if desc != "" {
		sentences = append(sentences, desc)
	}
	return strings.Join(sentences, " ")
}

func readOnlyAnnotations() *sdkmcp.ToolAnnotations {
	closed := false
	return &sdkmcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: &closed}
}

type listDatasetsInput struct{}

type datasetEntry struct {
	Name        string `json:"name" jsonschema:"dataset name"`
	Kind        string `json:"kind" jsonschema:"table, view, dataset, or perspective"`
	Table       string `json:"table" jsonschema:"backing table, empty when the dataset is its own table"`
	Description string `json:"description,omitempty" jsonschema:"per-dataset description to choose by, omitted when none is known"`
}

type listDatasetsOutput struct {
	Datasource  string         `json:"datasource,omitempty" jsonschema:"name of the datasource these tools serve, empty when the server was started with a bare connection string"`
	Description string         `json:"description,omitempty" jsonschema:"what the datasource holds, as configured on the datasource"`
	SchemaOnly  bool           `json:"schemaOnly,omitempty" jsonschema:"true in schema-only mode, where row data is not available"`
	Datasets    []datasetEntry `json:"datasets" jsonschema:"every dataset list_datasets can address"`
}

func (t *tools) listDatasets(ctx context.Context, _ *sdkmcp.CallToolRequest, _ listDatasetsInput) (_ *sdkmcp.CallToolResult, out listDatasetsOutput, err error) {
	start := time.Now()
	defer func() {
		e := Event{Event: "tool_call", Tool: "list_datasets", DurationMS: time.Since(start).Milliseconds()}
		if err != nil {
			e.Outcome = "error"
			e.Error = err.Error()
		} else {
			e.Outcome = "ok"
			count := len(out.Datasets)
			e.Count = &count
		}
		t.record(e)
	}()
	entries, err := dataset.NewResolver(t.client, t.configDatasets, t.datasource).Resolve(ctx)
	if err != nil {
		return nil, listDatasetsOutput{}, err
	}
	out = listDatasetsOutput{Datasource: t.datasource, Description: t.description, SchemaOnly: t.schemaOnly, Datasets: make([]datasetEntry, 0, len(entries))}
	for _, entry := range entries {
		table := backingTable(entry)
		if table == entry.Name {
			table = ""
		}
		out.Datasets = append(out.Datasets, datasetEntry{Name: entry.Name, Kind: string(entry.Kind), Table: table, Description: entry.Description})
	}
	return nil, out, nil
}

type describeDatasetInput struct {
	Name string `json:"name" jsonschema:"dataset name to describe, as returned by list_datasets"`
}

type columnOutput struct {
	Name     string `json:"name" jsonschema:"column name"`
	Type     string `json:"type" jsonschema:"column type, empty when unknown"`
	Nullable *bool  `json:"nullable" jsonschema:"whether the column allows null, null when unknown"`
}

type indexOutput struct {
	Name       string   `json:"name" jsonschema:"index name"`
	Columns    []string `json:"columns" jsonschema:"indexed columns in key order"`
	Unique     bool     `json:"unique" jsonschema:"whether the index is unique"`
	Type       string   `json:"type,omitempty" jsonschema:"index type such as btree, gin, or FULLTEXT, omitted when unknown"`
	Visible    *bool    `json:"visible,omitempty" jsonschema:"whether the index is visible, omitted when unknown"`
	Expression string   `json:"expression,omitempty" jsonschema:"functional index expression, omitted when none or unknown"`
	Partial    *bool    `json:"partial,omitempty" jsonschema:"whether the index is partial, omitted when unknown"`
	Predicate  string   `json:"predicate,omitempty" jsonschema:"partial index predicate, omitted when none or unknown"`
}

type partitionOutput struct {
	Name         string `json:"name" jsonschema:"partition name"`
	Subpartition string `json:"subpartition,omitempty" jsonschema:"subpartition name, omitted when none"`
	Description  string `json:"description,omitempty" jsonschema:"partition bound, omitted when none"`
	RowEstimate  *int64 `json:"rowEstimate,omitempty" jsonschema:"estimated rows in the partition, omitted when unknown"`
	TotalBytes   *int64 `json:"totalBytes,omitempty" jsonschema:"total bytes of the partition, omitted when unknown"`
}

type partitioningOutput struct {
	Method                 string            `json:"method" jsonschema:"partitioning method such as RANGE, LIST, or HASH"`
	Expression             string            `json:"expression,omitempty" jsonschema:"partition key expression or columns, omitted when empty"`
	SubpartitionMethod     string            `json:"subpartitionMethod,omitempty" jsonschema:"subpartitioning method, omitted when none"`
	SubpartitionExpression string            `json:"subpartitionExpression,omitempty" jsonschema:"subpartition key expression, omitted when none"`
	Partitions             []partitionOutput `json:"partitions" jsonschema:"partitions of the table"`
}

type foreignKeyOutput struct {
	Column           string `json:"column" jsonschema:"column holding the foreign key"`
	ReferencesTable  string `json:"referencesTable" jsonschema:"referenced table"`
	ReferencesColumn string `json:"referencesColumn" jsonschema:"referenced column"`
}

type referencedByOutput struct {
	FromTable  string `json:"fromTable" jsonschema:"table holding the foreign key"`
	FromColumn string `json:"fromColumn" jsonschema:"column holding the foreign key"`
	ToColumn   string `json:"toColumn" jsonschema:"column in this dataset that is referenced"`
}

type describeDatasetOutput struct {
	Name         string               `json:"name" jsonschema:"dataset name"`
	Kind         string               `json:"kind" jsonschema:"table, view, dataset, or perspective"`
	Table        string               `json:"table,omitempty" jsonschema:"backing or parent table, omitted when it equals the dataset name"`
	Description  string               `json:"description,omitempty" jsonschema:"per-dataset description, omitted when none is known"`
	SQL          string               `json:"sql,omitempty" jsonschema:"saved SQL for a SQL dataset, omitted otherwise"`
	Engine       string               `json:"engine,omitempty" jsonschema:"storage engine, omitted when unknown"`
	RowFormat    string               `json:"rowFormat,omitempty" jsonschema:"row format, omitted when unknown"`
	Collation    string               `json:"collation,omitempty" jsonschema:"table collation, omitted when unknown"`
	AccessMethod string               `json:"accessMethod,omitempty" jsonschema:"access method, omitted when unknown"`
	Tablespace   string               `json:"tablespace,omitempty" jsonschema:"tablespace, omitted when unknown or default"`
	Partitioning *partitioningOutput  `json:"partitioning,omitempty" jsonschema:"partitioning scheme, omitted when not partitioned or unknown"`
	Columns      []columnOutput       `json:"columns" jsonschema:"columns in schema order"`
	PrimaryKey   []string             `json:"primaryKey" jsonschema:"primary key columns in key order, empty when none, null for a saved SQL dataset"`
	Indexes      []indexOutput        `json:"indexes" jsonschema:"indexes on the backing table, null for a saved SQL dataset"`
	ForeignKeys  []foreignKeyOutput   `json:"foreignKeys" jsonschema:"outbound foreign keys, null for a saved SQL dataset"`
	ReferencedBy []referencedByOutput `json:"referencedBy" jsonschema:"inbound foreign keys from other tables, null for a saved SQL dataset"`
}

func (t *tools) describeDataset(ctx context.Context, _ *sdkmcp.CallToolRequest, input describeDatasetInput) (_ *sdkmcp.CallToolResult, out describeDatasetOutput, err error) {
	name := strings.TrimSpace(input.Name)
	start := time.Now()
	defer func() {
		e := Event{Event: "tool_call", Tool: "describe_dataset", Dataset: name, DurationMS: time.Since(start).Milliseconds()}
		if err != nil {
			e.Outcome = "error"
			e.Error = err.Error()
		} else {
			e.Outcome = "ok"
		}
		t.record(e)
	}()
	if name == "" {
		return nil, describeDatasetOutput{}, fmt.Errorf("name must not be empty")
	}
	ds, err := dataset.Lookup(ctx, t.client, t.configDatasets, t.datasource, name)
	if err != nil {
		return nil, describeDatasetOutput{}, err
	}
	out = describeDatasetOutput{Name: ds.Name, Kind: string(ds.Kind), Description: ds.Description}
	if table := backingTable(ds); table != "" && table != ds.Name {
		out.Table = table
	}
	if ds.Kind == dataset.KindDataset {
		if t.schemaOnly {
			return nil, describeDatasetOutput{}, db.ErrSchemaOnly
		}
		cols, err := dataset.NewExecutor(t.client).Columns(ctx, ds)
		if err != nil {
			return nil, describeDatasetOutput{}, err
		}
		out.Columns = columnsOutput(cols, false)
		out.SQL = ds.SQL
		return nil, out, nil
	}

	detail, err := schema.LoadTable(ctx, t.client, backingTable(ds))
	if err != nil {
		return nil, describeDatasetOutput{}, err
	}
	tables, err := schema.Load(ctx, t.client)
	if err != nil {
		return nil, describeDatasetOutput{}, err
	}
	out.Engine = detail.Detail.Engine
	out.RowFormat = detail.Detail.RowFormat
	out.Collation = detail.Detail.Collation
	out.AccessMethod = detail.Detail.AccessMethod
	out.Tablespace = detail.Detail.Tablespace
	out.Partitioning = partitioningOutputFrom(detail.Detail.Partitioning)
	out.Columns = columnsOutput(detail.Columns, true)
	out.PrimaryKey = detail.PrimaryKey
	if out.PrimaryKey == nil {
		out.PrimaryKey = []string{}
	}
	out.Indexes = make([]indexOutput, 0, len(detail.Indexes))
	for _, idx := range detail.Indexes {
		columns := idx.Columns
		if columns == nil {
			columns = []string{}
		}
		out.Indexes = append(out.Indexes, indexOutput{Name: idx.Name, Columns: columns, Unique: idx.Unique, Type: idx.Type, Visible: idx.Visible, Expression: idx.Expression, Partial: idx.Partial, Predicate: idx.Predicate})
	}
	out.ForeignKeys = make([]foreignKeyOutput, 0, len(detail.ForeignKeys))
	for _, fk := range detail.ForeignKeys {
		out.ForeignKeys = append(out.ForeignKeys, foreignKeyOutput{Column: fk.Column, ReferencesTable: fk.ReferencedTable, ReferencesColumn: fk.ReferencedColumn})
	}
	out.ReferencedBy = make([]referencedByOutput, 0)
	for _, table := range tables {
		if table.Name != backingTable(ds) {
			continue
		}
		out.ReferencedBy = make([]referencedByOutput, 0, len(table.ReferencedBy))
		for _, inbound := range table.ReferencedBy {
			out.ReferencedBy = append(out.ReferencedBy, referencedByOutput{FromTable: inbound.FromTable, FromColumn: inbound.FromColumn, ToColumn: inbound.ToColumn})
		}
	}
	return nil, out, nil
}

func partitioningOutputFrom(p *db.Partitioning) *partitioningOutput {
	if p == nil {
		return nil
	}
	out := &partitioningOutput{
		Method:                 p.Method,
		Expression:             p.Expression,
		SubpartitionMethod:     p.SubpartitionMethod,
		SubpartitionExpression: p.SubpartitionExpression,
		Partitions:             make([]partitionOutput, 0, len(p.Partitions)),
	}
	for _, part := range p.Partitions {
		out.Partitions = append(out.Partitions, partitionOutput{
			Name:         part.Name,
			Subpartition: part.Subpartition,
			Description:  part.Description,
			RowEstimate:  part.RowEstimate,
			TotalBytes:   part.TotalBytes,
		})
	}
	return out
}

type filterInput struct {
	Column   string `json:"column" jsonschema:"column to filter on"`
	Operator string `json:"operator" jsonschema:"one of =, like, >, <, >=, <="`
	Value    any    `json:"value" jsonschema:"value to compare against, bound as a parameter"`
}

type sortInput struct {
	Column string `json:"column" jsonschema:"column to sort by"`
	Desc   bool   `json:"desc,omitempty" jsonschema:"true for descending order"`
}

type queryDatasetInput struct {
	Name     string         `json:"name" jsonschema:"dataset name to query, as returned by list_datasets"`
	Page     int            `json:"page,omitempty" jsonschema:"1-based page number, 0 means the first page"`
	PageSize int            `json:"pageSize,omitempty" jsonschema:"rows per page, at most 200, 0 uses the default of 50"`
	Filters  []filterInput  `json:"filters,omitempty" jsonschema:"conditions combined with AND"`
	Sort     []sortInput    `json:"sort,omitempty" jsonschema:"ordering clauses in priority order"`
	Columns  []string       `json:"columns,omitempty" jsonschema:"columns to select, empty means all columns"`
	Params   map[string]any `json:"params,omitempty" jsonschema:"values for the dataset :variables by name"`
}

type queryDatasetOutput struct {
	Dataset    string           `json:"dataset" jsonschema:"dataset that was queried"`
	Columns    []columnOutput   `json:"columns" jsonschema:"result columns in order"`
	Rows       []map[string]any `json:"rows" jsonschema:"one page of rows, empty when nothing matched"`
	Page       int              `json:"page" jsonschema:"page that was returned"`
	PageSize   int              `json:"pageSize" jsonschema:"page size that was used"`
	TotalRows  *int64           `json:"totalRows" jsonschema:"rows matching the filters, null when unknown"`
	TotalPages *int             `json:"totalPages" jsonschema:"pages available at this page size, null when unknown"`
	HasMore    bool             `json:"hasMore" jsonschema:"whether another page follows"`
}

func (t *tools) queryDataset(ctx context.Context, _ *sdkmcp.CallToolRequest, input queryDatasetInput) (_ *sdkmcp.CallToolResult, out queryDatasetOutput, err error) {
	name := strings.TrimSpace(input.Name)
	start := time.Now()
	defer func() {
		e := Event{Event: "tool_call", Tool: "query_dataset", Dataset: name, DurationMS: time.Since(start).Milliseconds()}
		if err != nil {
			e.Outcome = "error"
			e.Error = err.Error()
		} else {
			e.Outcome = "ok"
			rows := int64(len(out.Rows))
			e.Rows = &rows
		}
		t.record(e)
	}()
	if t.schemaOnly {
		return nil, queryDatasetOutput{}, db.ErrSchemaOnly
	}
	if name == "" {
		return nil, queryDatasetOutput{}, fmt.Errorf("name must not be empty")
	}
	if input.Page < 0 {
		return nil, queryDatasetOutput{}, fmt.Errorf("page must not be negative")
	}
	if input.PageSize < 0 {
		return nil, queryDatasetOutput{}, fmt.Errorf("pageSize must not be negative")
	}
	if input.PageSize > maxPageSize {
		return nil, queryDatasetOutput{}, fmt.Errorf("pageSize must not exceed %d", maxPageSize)
	}

	ds, err := dataset.Lookup(ctx, t.client, t.configDatasets, t.datasource, name)
	if err != nil {
		return nil, queryDatasetOutput{}, err
	}
	ds.Params = make(map[string]any, len(input.Params))
	for name, value := range input.Params {
		ds.Params[name] = bindValue(value)
	}
	unbound, err := ds.UnboundVariables()
	if err != nil {
		return nil, queryDatasetOutput{}, err
	}
	if len(unbound) > 0 {
		names := make([]string, len(unbound))
		for i, v := range unbound {
			names[i] = v.Name
		}
		return nil, queryDatasetOutput{}, fmt.Errorf("missing values for variables: %s", strings.Join(names, ", "))
	}

	var filters []dataset.Filter
	for _, f := range input.Filters {
		filters = append(filters, dataset.Filter{Column: f.Column, Operator: f.Operator, Value: bindValue(f.Value)})
	}
	var sorts []dataset.Sort
	for _, s := range input.Sort {
		sorts = append(sorts, dataset.Sort{Column: s.Column, Desc: s.Desc})
	}

	opts := dataset.QueryOptions{Page: input.Page, PageSize: input.PageSize, Filters: filters, Sort: sorts, Columns: input.Columns}
	dataset.ApplyPreset(&opts, ds, filters, sorts, input.Columns)

	result, err := dataset.NewExecutor(t.client).Query(ctx, ds, opts)
	if err != nil {
		return nil, queryDatasetOutput{}, err
	}

	rows := make([]map[string]any, 0, len(result.Rows))
	for _, row := range result.Rows {
		normalized := make(map[string]any, len(row))
		for key, value := range row {
			normalized[key] = render.JSONValue(value)
		}
		rows = append(rows, normalized)
	}
	return nil, queryDatasetOutput{
		Dataset:    ds.Name,
		Columns:    columnsOutput(result.Columns, ds.Table != ""),
		Rows:       rows,
		Page:       result.Page,
		PageSize:   result.PageSize,
		TotalRows:  result.TotalRows,
		TotalPages: result.TotalPages,
		HasMore:    result.HasMore,
	}, nil
}

type tableStatsInput struct {
	Name string `json:"name" jsonschema:"dataset name to report statistics for, as returned by list_datasets"`
}

type tableStatsOutput struct {
	Table             string  `json:"table" jsonschema:"backing table the statistics describe"`
	RowEstimate       *int64  `json:"rowEstimate" jsonschema:"planner row estimate, null when unknown"`
	TotalBytes        *int64  `json:"totalBytes" jsonschema:"table plus indexes and overflow, null when unknown"`
	TableBytes        *int64  `json:"tableBytes" jsonschema:"data pages only, null when unknown"`
	IndexBytes        *int64  `json:"indexBytes" jsonschema:"all indexes, null when unknown"`
	FreeBytes         *int64  `json:"freeBytes" jsonschema:"unused or fragmented space, null when unknown"`
	Description       *string `json:"description" jsonschema:"table comment or description, null when none"`
	LastAnalyzed      *string `json:"lastAnalyzed" jsonschema:"last analyzed time as RFC3339, null when unknown"`
	LastVacuumed      *string `json:"lastVacuumed" jsonschema:"last vacuumed time as RFC3339, null when unknown"`
	CreatedAt         *string `json:"createdAt" jsonschema:"creation time as RFC3339, null when unknown"`
	Engine            *string `json:"engine" jsonschema:"storage engine, null when unknown"`
	NextAutoIncrement *int64  `json:"nextAutoIncrement" jsonschema:"next auto-increment value, null when unknown"`
}

func (t *tools) tableStats(ctx context.Context, _ *sdkmcp.CallToolRequest, input tableStatsInput) (_ *sdkmcp.CallToolResult, out tableStatsOutput, err error) {
	name := strings.TrimSpace(input.Name)
	start := time.Now()
	defer func() {
		e := Event{Event: "tool_call", Tool: "table_stats", Dataset: name, DurationMS: time.Since(start).Milliseconds()}
		if err != nil {
			e.Outcome = "error"
			e.Error = err.Error()
		} else {
			e.Outcome = "ok"
		}
		t.record(e)
	}()
	if name == "" {
		return nil, tableStatsOutput{}, fmt.Errorf("name must not be empty")
	}
	ds, err := dataset.Lookup(ctx, t.client, t.configDatasets, t.datasource, name)
	if err != nil {
		return nil, tableStatsOutput{}, err
	}
	if ds.Kind == dataset.KindDataset {
		return nil, tableStatsOutput{}, fmt.Errorf("%q is a sql dataset; statistics are for tables", ds.Name)
	}
	backing := backingTable(ds)
	entries, err := t.client.ListTables(ctx)
	if err != nil {
		return nil, tableStatsOutput{}, err
	}
	for _, entry := range entries {
		if entry.Name == backing && entry.Kind == db.KindView {
			return nil, tableStatsOutput{}, fmt.Errorf("%q is a view; statistics are for tables", backing)
		}
	}
	provider, ok := t.client.(db.StatsProvider)
	if !ok {
		return nil, tableStatsOutput{}, fmt.Errorf("statistics are not available for this database")
	}
	stats, err := provider.TableStats(ctx, backing)
	if err != nil {
		return nil, tableStatsOutput{}, err
	}
	return nil, tableStatsOutput{
		Table:             backing,
		RowEstimate:       stats.RowEstimate,
		TotalBytes:        stats.TotalBytes,
		TableBytes:        stats.TableBytes,
		IndexBytes:        stats.IndexBytes,
		FreeBytes:         stats.FreeBytes,
		Description:       optionalString(stats.Description),
		LastAnalyzed:      optionalTime(stats.LastAnalyzed),
		LastVacuumed:      optionalTime(stats.LastVacuumed),
		CreatedAt:         optionalTime(stats.CreatedAt),
		Engine:            optionalString(stats.Engine),
		NextAutoIncrement: stats.NextAutoIncr,
	}, nil
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	formatted := t.UTC().Format(time.RFC3339)
	return &formatted
}

// bindValue converts a JSON-decoded tool argument value into the Go value
// the executor should bind as a parameter. JSON numbers decode as float64,
// so an integral value becomes an int64, which drivers bind as an integer
// instead of a float. Integers past the exact float64 range have already
// rounded during decoding and cannot be recovered here.
func bindValue(v any) any {
	f, ok := v.(float64)
	if !ok {
		return v
	}
	if f != float64(int64(f)) {
		return v
	}
	return int64(f)
}

func backingTable(ds dataset.Dataset) string {
	if ds.Kind == dataset.KindPerspective && ds.ParentTable != "" {
		return ds.ParentTable
	}
	return ds.Table
}

func columnsOutput(cols []db.Column, nullabilityKnown bool) []columnOutput {
	out := make([]columnOutput, 0, len(cols))
	for _, c := range cols {
		column := columnOutput{Name: c.Name, Type: c.Type}
		if nullabilityKnown {
			nullable := c.Nullable
			column.Nullable = &nullable
		}
		out = append(out, column)
	}
	return out
}
