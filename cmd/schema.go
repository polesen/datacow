package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/render"
	"github.com/polesen/datacow/internal/core/schema"
)

// schemaFlags registers the flags every schema command shares.
func schemaFlags(cmd *cobra.Command) {
	cmd.Flags().StringP("output", "o", "", "output format: table, json, or jsonl (default: table on a terminal, jsonl when piped)")
}

// schemaOutputPolicy resolves -o for the schema commands. They describe the
// catalog rather than stream data, so there is no row cap and only the render
// formats apply. A terminal gets a table; a pipe gets JSON lines, matching
// query. The name is case-insensitive, so -o JSON works.
func schemaOutputPolicy(format string, isTerminal bool) (render.Format, error) {
	return resolveFormat(strings.ToLower(format), isTerminal)
}

// exactArgs requires exactly n positional arguments with the usage status main
// expects.
func exactArgs(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if len(args) != n {
			return usageErrorf("%s: expected %d argument(s), got %d", cmd.CommandPath(), n, len(args))
		}
		return nil
	}
}

func newSchemaCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "schema",
		Short: "Inspect the physical catalog",
		Long: "Inspect the physical tables and views a datasource reports. These commands\n" +
			"read the catalog only: a configured dataset or perspective is not addressable\n" +
			"here, and `datacow datasets describe` is the universal form that resolves any\n" +
			"name.",
		Args: rootArgs,
		RunE: parentHelp,
	}

	list := &cobra.Command{
		Use:   "list",
		Short: "List the physical tables and views",
		Long: "List the physical tables and views the driver reports, with the kind of each\n" +
			"one. `datacow datasets list` also lists configured datasets and perspectives.",
		Args: noArgs,
		RunE: runSchemaList,
	}

	describe := &cobra.Command{
		Use:   "describe <table>",
		Short: "Describe one physical table or view",
		Long: "Report the columns, primary key, indexes, and outbound foreign keys of a\n" +
			"physical table or view. The name must be in the catalog: a configured dataset\n" +
			"or perspective is an error, and `datacow datasets describe` resolves those.\n" +
			"This bypasses config shadowing, so a table with the same name as a configured\n" +
			"dataset still describes the table.",
		Args: exactArgs(1),
		RunE: runSchemaDescribe,
	}

	indexes := &cobra.Command{
		Use:   "indexes <table>",
		Short: "Show the indexes on a table",
		Args:  exactArgs(1),
		RunE:  runSchemaIndexes,
	}

	fks := &cobra.Command{
		Use:   "fks <table>",
		Short: "Show the foreign keys a table holds",
		Long: "List the outbound foreign keys on a table: the column, the table it\n" +
			"references, and the referenced column. Reverse relationships are not\n" +
			"listed.",
		Args: exactArgs(1),
		RunE: runSchemaFKs,
	}

	stats := &cobra.Command{
		Use:   "stats <table>",
		Short: "Show catalog statistics for a table",
		Long: "Report estimates and sizes from the database catalog: row estimate, byte\n" +
			"sizes, description, last analyze and vacuum, creation time, engine, and the\n" +
			"next auto-increment value. A field the driver cannot report is null. A view\n" +
			"has no statistics, and SQLite does not implement them; both exit 1.",
		Args: exactArgs(1),
		RunE: runSchemaStats,
	}

	for _, sub := range []*cobra.Command{list, describe, indexes, fks, stats} {
		schemaFlags(sub)
	}
	cmd.AddCommand(list, describe, indexes, fks, stats)
	return cmd
}

func runSchemaList(cmd *cobra.Command, _ []string) error {
	format, err := schemaOutput(cmd)
	if err != nil {
		return err
	}
	conn, err := openConnection(cmd)
	if err != nil {
		return err
	}
	defer conn.Close()

	entries, err := conn.client.ListTables(cmd.Context())
	if err != nil {
		return err
	}

	values := make([]tableJSON, len(entries))
	rows := make([][]string, len(entries))
	for i, e := range entries {
		values[i] = tableJSON{Name: e.Name, Kind: string(e.Kind)}
		rows[i] = []string{e.Name, string(e.Kind)}
	}
	return writeList(cmd.OutOrStdout(), format, values, []string{"name", "kind"}, rows)
}

func runSchemaDescribe(cmd *cobra.Command, args []string) error {
	format, err := schemaOutput(cmd)
	if err != nil {
		return err
	}
	conn, err := openConnectionForDataset(cmd, args[0])
	if err != nil {
		return err
	}
	defer conn.Close()

	entry, err := catalogEntry(cmd.Context(), conn, strings.TrimSpace(args[0]))
	if err != nil {
		return err
	}

	detail, err := describeCatalog(cmd.Context(), conn.client, entry.Name, string(entry.Kind), entry.Name)
	if err != nil {
		return err
	}
	return writeObject(cmd.OutOrStdout(), format, detail, renderDescribe)
}

// describeCatalog builds the report for the catalog-backed name `name`, which
// resolves to the physical table `table`. The dataset kind supplies perspective,
// and the catalog kind supplies table or view. The primary key normalizes to an
// empty array so null always means "not applicable to a SQL dataset".
func describeCatalog(ctx context.Context, client db.Client, name, kind, table string) (describeJSON, error) {
	detail, err := schema.LoadTable(ctx, client, table)
	if err != nil {
		return describeJSON{}, err
	}
	primaryKey := detail.PrimaryKey
	if primaryKey == nil {
		primaryKey = []string{}
	}
	catalogKind := string(detail.Kind)
	if kind == string(dataset.KindPerspective) {
		catalogKind = kind
	}
	report := describeJSON{
		Name:         name,
		Kind:         catalogKind,
		Engine:       detail.Detail.Engine,
		RowFormat:    detail.Detail.RowFormat,
		Collation:    detail.Detail.Collation,
		AccessMethod: detail.Detail.AccessMethod,
		Tablespace:   detail.Detail.Tablespace,
		Partitioning: partitioningJSONFrom(detail.Detail.Partitioning),
		Columns:      columnsJSON(detail.Columns, true),
		PrimaryKey:   primaryKey,
		Indexes:      indexesJSON(detail.Indexes),
		ForeignKeys:  foreignKeysJSON(detail.ForeignKeys),
	}
	if table != name {
		report.Table = table
	}
	return report, nil
}

// describeDataset builds the report for a name resolved through dataset.Lookup.
// A SQL dataset answers with the columns its query returns and no catalog
// sections; everything else reads the physical table it names.
func describeDataset(ctx context.Context, client db.Client, ds dataset.Dataset) (describeJSON, error) {
	if ds.Kind == dataset.KindDataset {
		cols, err := dataset.NewExecutor(client).Columns(ctx, ds)
		if err != nil {
			return describeJSON{}, err
		}
		return describeJSON{
			Name:    ds.Name,
			Kind:    string(ds.Kind),
			Columns: columnsJSON(cols, false),
			// PrimaryKey, Indexes, ForeignKeys stay nil: not applicable.
		}, nil
	}
	return describeCatalog(ctx, client, ds.Name, string(ds.Kind), ds.Table)
}

func runSchemaIndexes(cmd *cobra.Command, args []string) error {
	format, err := schemaOutput(cmd)
	if err != nil {
		return err
	}
	conn, err := openConnectionForDataset(cmd, args[0])
	if err != nil {
		return err
	}
	defer conn.Close()

	entry, err := catalogEntry(cmd.Context(), conn, strings.TrimSpace(args[0]))
	if err != nil {
		return err
	}
	indexes, err := conn.client.Indexes(cmd.Context(), entry.Name)
	if err != nil {
		return err
	}

	values := indexesJSON(indexes)
	rows := make([][]string, len(values))
	for i, idx := range values {
		rows[i] = []string{idx.Name, yesNo(idx.Unique), strings.Join(idx.Columns, ",")}
	}
	return writeList(cmd.OutOrStdout(), format, values, []string{"name", "unique", "columns"}, rows)
}

func runSchemaFKs(cmd *cobra.Command, args []string) error {
	format, err := schemaOutput(cmd)
	if err != nil {
		return err
	}
	conn, err := openConnectionForDataset(cmd, args[0])
	if err != nil {
		return err
	}
	defer conn.Close()

	entry, err := catalogEntry(cmd.Context(), conn, strings.TrimSpace(args[0]))
	if err != nil {
		return err
	}
	fks, err := conn.client.ForeignKeys(cmd.Context(), entry.Name)
	if err != nil {
		return err
	}

	values := foreignKeysJSON(fks)
	rows := make([][]string, len(values))
	for i, fk := range values {
		rows[i] = []string{fk.Column, fk.ReferencesTable, fk.ReferencesColumn}
	}
	return writeList(cmd.OutOrStdout(), format, values, []string{"column", "references_table", "references_column"}, rows)
}

func runSchemaStats(cmd *cobra.Command, args []string) error {
	format, err := schemaOutput(cmd)
	if err != nil {
		return err
	}
	conn, err := openConnectionForDataset(cmd, args[0])
	if err != nil {
		return err
	}
	defer conn.Close()

	entry, err := catalogEntry(cmd.Context(), conn, strings.TrimSpace(args[0]))
	if err != nil {
		return err
	}
	if entry.Kind == db.KindView {
		return fmt.Errorf("%q is a view; statistics are for tables", entry.Name)
	}
	provider, ok := conn.client.(db.StatsProvider)
	if !ok {
		return fmt.Errorf("statistics are not available for this database")
	}
	stats, err := provider.TableStats(cmd.Context(), entry.Name)
	if err != nil {
		return err
	}

	return writeObject(cmd.OutOrStdout(), format, statsJSONFrom(entry.Name, stats), renderStats)
}

// catalogEntry resolves a schema verb's table argument. A name that exists only
// as a configured dataset or perspective is addressable but not part of the
// physical catalog, so it gets the same exit 3 as an unknown name and the
// message points at the universal verb.
func catalogEntry(ctx context.Context, conn *cliConnection, name string) (db.TableEntry, error) {
	entry, err := resolveTable(ctx, conn, name)
	if err != nil {
		var notPhysical *notPhysicalError
		if errors.As(err, &notPhysical) {
			return db.TableEntry{}, unknownObjectError(err)
		}
		return db.TableEntry{}, err
	}
	return entry, nil
}

// notPhysicalError reports a name that is addressable but not in the physical
// catalog, so a schema command cannot use it.
type notPhysicalError struct{ name string }

func (e *notPhysicalError) Error() string {
	return fmt.Sprintf("%q is not a physical table; use `datacow datasets describe %s` to inspect a dataset or perspective", e.name, e.name)
}

// resolveTable maps a positional argument to a catalog entry. ListTables is the
// whitelist: a name the driver does not report never reaches a catalog call. An
// unknown name goes through dataset.Lookup so it carries the same exit 3 and
// suggestion as query. A name that exists only as a configured dataset or
// perspective returns a notPhysicalError for the caller to classify.
func resolveTable(ctx context.Context, conn *cliConnection, name string) (db.TableEntry, error) {
	if name == "" {
		return db.TableEntry{}, usageErrorf("empty table name")
	}
	entries, err := conn.client.ListTables(ctx)
	if err != nil {
		return db.TableEntry{}, err
	}
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	_, lookupErr := dataset.Lookup(ctx, conn.client, conn.cfg.Datasets, conn.datasource, name)
	if lookupErr == nil {
		return db.TableEntry{}, &notPhysicalError{name: name}
	}
	if errors.Is(lookupErr, dataset.ErrNotFound) || errors.Is(lookupErr, dataset.ErrAmbiguous) {
		return db.TableEntry{}, unknownObjectError(lookupErr)
	}
	return db.TableEntry{}, lookupErr
}

// schemaOutput resolves -o for a schema command against the terminal seam.
func schemaOutput(cmd *cobra.Command) (render.Format, error) {
	output, _ := cmd.Flags().GetString("output") // error only if flag unregistered or wrong type, impossible here
	return schemaOutputPolicy(output, stdoutIsTerminal())
}

// writeList renders list values as a table, a JSON array, or one JSON object per
// line. Every schema list command goes through it, so the shapes stay consistent.
func writeList[T any](w io.Writer, format render.Format, values []T, headers []string, rows [][]string) error {
	switch format {
	case render.FormatTable:
		return render.WriteTable(w, headers, rows)
	case render.FormatJSON:
		b, err := json.MarshalIndent(values, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", b)
		return err
	case render.FormatJSONL:
		enc := json.NewEncoder(w)
		for _, v := range values {
			if err := enc.Encode(v); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unknown output format %q", format)
	}
}

// writeObject renders one object as a table through view, as indented JSON, or
// as one JSON line.
func writeObject[T any](w io.Writer, format render.Format, value T, view func(io.Writer, T) error) error {
	switch format {
	case render.FormatTable:
		return view(w, value)
	case render.FormatJSON:
		b, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "%s\n", b)
		return err
	case render.FormatJSONL:
		return json.NewEncoder(w).Encode(value)
	default:
		return fmt.Errorf("unknown output format %q", format)
	}
}

// tableJSON is one row of `datacow schema list`.
type tableJSON struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// columnJSON describes one column. Nullable is null for a SQL dataset, whose
// columns carry no nullability.
type columnJSON struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Nullable *bool  `json:"nullable"`
}

type indexJSON struct {
	Name       string   `json:"name"`
	Unique     bool     `json:"unique"`
	Columns    []string `json:"columns"`
	Type       string   `json:"type,omitempty"`
	Visible    *bool    `json:"visible,omitempty"`
	Expression string   `json:"expression,omitempty"`
	Partial    *bool    `json:"partial,omitempty"`
	Predicate  string   `json:"predicate,omitempty"`
}

type partitionJSON struct {
	Name         string `json:"name"`
	Subpartition string `json:"subpartition,omitempty"`
	Description  string `json:"description,omitempty"`
	RowEstimate  *int64 `json:"row_estimate,omitempty"`
	TotalBytes   *int64 `json:"total_bytes,omitempty"`
}

type partitioningJSON struct {
	Method                 string          `json:"method"`
	Expression             string          `json:"expression,omitempty"`
	SubpartitionMethod     string          `json:"subpartition_method,omitempty"`
	SubpartitionExpression string          `json:"subpartition_expression,omitempty"`
	Partitions             []partitionJSON `json:"partitions"`
}

type foreignKeyJSON struct {
	Column           string `json:"column"`
	ReferencesTable  string `json:"references_table"`
	ReferencesColumn string `json:"references_column"`
}

// describeJSON is one nested object per name. A null primary_key, indexes, or
// foreign_keys section means the name is a SQL dataset, where the catalog cannot
// answer; a catalog-backed table or view that genuinely has none renders [].
type describeJSON struct {
	Name         string            `json:"name"`
	Kind         string            `json:"kind"`
	Table        string            `json:"table,omitempty"`
	Engine       string            `json:"engine,omitempty"`
	RowFormat    string            `json:"row_format,omitempty"`
	Collation    string            `json:"collation,omitempty"`
	AccessMethod string            `json:"access_method,omitempty"`
	Tablespace   string            `json:"tablespace,omitempty"`
	Partitioning *partitioningJSON `json:"partitioning,omitempty"`
	Columns      []columnJSON      `json:"columns"`
	PrimaryKey   []string          `json:"primary_key"`
	Indexes      []indexJSON       `json:"indexes"`
	ForeignKeys  []foreignKeyJSON  `json:"foreign_keys"`
}

// statsJSON reports catalog statistics. Every field the driver cannot answer is
// null rather than a sentinel zero.
type statsJSON struct {
	Table             string  `json:"table"`
	RowEstimate       *int64  `json:"row_estimate"`
	TotalBytes        *int64  `json:"total_bytes"`
	TableBytes        *int64  `json:"table_bytes"`
	IndexBytes        *int64  `json:"index_bytes"`
	FreeBytes         *int64  `json:"free_bytes"`
	Description       *string `json:"description"`
	LastAnalyzed      *string `json:"last_analyzed"`
	LastVacuumed      *string `json:"last_vacuumed"`
	CreatedAt         *string `json:"created_at"`
	Engine            *string `json:"engine"`
	NextAutoIncrement *int64  `json:"next_auto_increment"`
}

func columnsJSON(cols []db.Column, nullabilityKnown bool) []columnJSON {
	out := make([]columnJSON, 0, len(cols))
	for _, c := range cols {
		value := columnJSON{Name: c.Name, Type: c.Type}
		if nullabilityKnown {
			nullable := c.Nullable
			value.Nullable = &nullable
		}
		out = append(out, value)
	}
	return out
}

func indexesJSON(indexes []db.Index) []indexJSON {
	out := make([]indexJSON, 0, len(indexes))
	for _, idx := range indexes {
		columns := idx.Columns
		if columns == nil {
			columns = []string{}
		}
		out = append(out, indexJSON{Name: idx.Name, Unique: idx.Unique, Columns: columns, Type: idx.Type, Visible: idx.Visible, Expression: idx.Expression, Partial: idx.Partial, Predicate: idx.Predicate})
	}
	return out
}

func partitioningJSONFrom(p *db.Partitioning) *partitioningJSON {
	if p == nil {
		return nil
	}
	out := &partitioningJSON{
		Method:                 p.Method,
		Expression:             p.Expression,
		SubpartitionMethod:     p.SubpartitionMethod,
		SubpartitionExpression: p.SubpartitionExpression,
		Partitions:             make([]partitionJSON, 0, len(p.Partitions)),
	}
	for _, part := range p.Partitions {
		out.Partitions = append(out.Partitions, partitionJSON{
			Name:         part.Name,
			Subpartition: part.Subpartition,
			Description:  part.Description,
			RowEstimate:  part.RowEstimate,
			TotalBytes:   part.TotalBytes,
		})
	}
	return out
}

func foreignKeysJSON(fks []db.ForeignKey) []foreignKeyJSON {
	out := make([]foreignKeyJSON, 0, len(fks))
	for _, fk := range fks {
		out = append(out, foreignKeyJSON{
			Column:           fk.Column,
			ReferencesTable:  fk.ReferencedTable,
			ReferencesColumn: fk.ReferencedColumn,
		})
	}
	return out
}

func statsJSONFrom(table string, stats db.TableStats) statsJSON {
	return statsJSON{
		Table:             table,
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
	}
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

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// sectionWriter writes a sectioned human view and records the first error, so the
// renderer reads top to bottom without an error check on every line.
type sectionWriter struct {
	w   io.Writer
	err error
}

func (s *sectionWriter) line(text string) {
	if s.err != nil {
		return
	}
	_, s.err = io.WriteString(s.w, text+"\n")
}

func (s *sectionWriter) table(headers []string, rows [][]string) {
	if s.err != nil {
		return
	}
	s.err = render.WriteTable(s.w, headers, rows)
}

// renderDescribe writes the table view for one describe report.
func renderDescribe(w io.Writer, detail describeJSON) error {
	out := &sectionWriter{w: w}
	out.line("name: " + detail.Name)
	out.line("kind: " + detail.Kind)
	if detail.Table != "" {
		out.line("table: " + detail.Table)
	}
	if detail.Engine != "" {
		out.line("engine: " + detail.Engine)
	}
	if detail.RowFormat != "" {
		out.line("row_format: " + detail.RowFormat)
	}
	if detail.Collation != "" {
		out.line("collation: " + detail.Collation)
	}
	if detail.AccessMethod != "" {
		out.line("access_method: " + detail.AccessMethod)
	}
	if detail.Tablespace != "" {
		out.line("tablespace: " + detail.Tablespace)
	}
	if detail.Partitioning != nil {
		line := "partitioning: " + detail.Partitioning.Method
		if detail.Partitioning.Expression != "" {
			line += " (" + detail.Partitioning.Expression + ")"
		}
		names := make([]string, 0, len(detail.Partitioning.Partitions))
		for _, p := range detail.Partitioning.Partitions {
			name := p.Name
			if p.Subpartition != "" {
				name += "/" + p.Subpartition
			}
			names = append(names, name)
		}
		if len(names) > 0 {
			line += ": " + strings.Join(names, ", ")
		}
		out.line(line)
	}

	out.line("")
	out.line("columns")
	rows := make([][]string, len(detail.Columns))
	for i, c := range detail.Columns {
		nullable := "unknown"
		if c.Nullable != nil {
			nullable = yesNo(*c.Nullable)
		}
		rows[i] = []string{c.Name, c.Type, nullable}
	}
	out.table([]string{"name", "type", "nullable"}, rows)

	if detail.Indexes == nil {
		out.line("")
		out.line("indexes and foreign keys are not applicable to a sql dataset")
		return out.err
	}

	out.line("")
	out.line("primary key")
	if len(detail.PrimaryKey) == 0 {
		out.line("(none)")
	} else {
		out.line(strings.Join(detail.PrimaryKey, ", "))
	}

	out.line("")
	out.line("indexes")
	if len(detail.Indexes) == 0 {
		out.line("(none)")
	} else {
		rows := make([][]string, len(detail.Indexes))
		for i, idx := range detail.Indexes {
			rows[i] = []string{idx.Name, yesNo(idx.Unique), strings.Join(idx.Columns, ",")}
		}
		out.table([]string{"name", "unique", "columns"}, rows)
	}

	out.line("")
	out.line("foreign keys")
	if len(detail.ForeignKeys) == 0 {
		out.line("(none)")
		return out.err
	}
	rows = make([][]string, len(detail.ForeignKeys))
	for i, fk := range detail.ForeignKeys {
		rows[i] = []string{fk.Column, fk.ReferencesTable, fk.ReferencesColumn}
	}
	out.table([]string{"column", "references_table", "references_column"}, rows)
	return out.err
}

// renderStats writes the table view for one stats report.
func renderStats(w io.Writer, stats statsJSON) error {
	fields := []struct {
		name  string
		value string
	}{
		{"table", stats.Table},
		{"row_estimate", formatInt(stats.RowEstimate)},
		{"total_bytes", formatInt(stats.TotalBytes)},
		{"table_bytes", formatInt(stats.TableBytes)},
		{"index_bytes", formatInt(stats.IndexBytes)},
		{"free_bytes", formatInt(stats.FreeBytes)},
		{"description", formatString(stats.Description)},
		{"last_analyzed", formatString(stats.LastAnalyzed)},
		{"last_vacuumed", formatString(stats.LastVacuumed)},
		{"created_at", formatString(stats.CreatedAt)},
		{"engine", formatString(stats.Engine)},
		{"next_auto_increment", formatInt(stats.NextAutoIncrement)},
	}
	rows := make([][]string, len(fields))
	for i, f := range fields {
		rows[i] = []string{f.name, f.value}
	}
	return render.WriteTable(w, []string{"field", "value"}, rows)
}

func formatInt(v *int64) string {
	if v == nil {
		return "null"
	}
	return strconv.FormatInt(*v, 10)
}

func formatString(v *string) string {
	if v == nil {
		return "null"
	}
	return *v
}
