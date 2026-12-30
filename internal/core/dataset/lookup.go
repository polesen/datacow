package dataset

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/db"
)

// ErrNotFound reports that no addressable dataset matched the requested name.
var ErrNotFound = errors.New("dataset not found")

// ErrAmbiguous reports that a name matches more than one addressable dataset.
var ErrAmbiguous = errors.New("ambiguous dataset name")

// NotFoundError names the requested dataset and, when it is close to one that
// exists, the names it could have meant.
type NotFoundError struct {
	Name        string
	Suggestions []string
}

func (e *NotFoundError) Error() string {
	if len(e.Suggestions) == 0 {
		return fmt.Sprintf("dataset %q not found", e.Name)
	}
	quoted := make([]string, len(e.Suggestions))
	for i, s := range e.Suggestions {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	if len(quoted) == 1 {
		return fmt.Sprintf("dataset %q not found; did you mean %s?", e.Name, quoted[0])
	}
	return fmt.Sprintf("dataset %q not found; did you mean one of %s?", e.Name, strings.Join(quoted, ", "))
}

func (e *NotFoundError) Is(target error) bool { return target == ErrNotFound }

// AmbiguousError names the requested dataset and every candidate it matched.
type AmbiguousError struct {
	Name       string
	Candidates []string
}

func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("ambiguous dataset name %q: matches %s", e.Name, strings.Join(e.Candidates, " and "))
}

func (e *AmbiguousError) Is(target error) bool { return target == ErrAmbiguous }

// Lookup resolves name within the datasource's scope. Config datasets win, so a
// saved SQL dataset shadows a table of the same name and resolves without a
// catalog query. A table-backed config dataset or perspective with no authored
// description is the exception: the catalog is queried once to fall back to the
// table comment. Physical tables and views come next, then perspectives.
//
// Matching is exact. Two matches in the winning tier are an AmbiguousError;
// no match is a NotFoundError carrying nearby names.
func Lookup(ctx context.Context, client db.Client, configDatasets []config.DatasetConfig, datasource, name string) (Dataset, error) {
	if name == "" {
		return Dataset{}, fmt.Errorf("lookup: empty dataset name")
	}
	configEntries, perspectives := scopedEntries(configDatasets, datasource)

	var configMatches []Dataset
	for _, ds := range configEntries {
		if ds.Name == name {
			configMatches = append(configMatches, ds)
		}
	}
	if len(configMatches) > 0 {
		match, err := only(name, configMatches)
		if err != nil {
			return Dataset{}, err
		}
		return withCatalogDescription(ctx, client, match)
	}

	entries, err := client.ListTables(ctx)
	if err != nil {
		return Dataset{}, fmt.Errorf("list tables: %w", err)
	}
	var tableMatches []Dataset
	for _, e := range entries {
		if e.Name == name {
			tableMatches = append(tableMatches, Dataset{Name: e.Name, Description: e.Description, Table: e.Name, Kind: kindFromTableKind(e.Kind)})
		}
	}
	if len(tableMatches) > 0 {
		return only(name, tableMatches)
	}

	var perspectiveMatches []Dataset
	for _, p := range perspectives {
		if p.Name == name {
			perspectiveMatches = append(perspectiveMatches, p)
		}
	}
	if len(perspectiveMatches) > 0 {
		match, err := only(name, perspectiveMatches)
		if err != nil {
			return Dataset{}, err
		}
		if match.Description == "" {
			match.Description = descriptionFromEntries(entries, match.ParentTable)
		}
		return match, nil
	}

	names := make([]string, 0, len(configEntries)+len(entries)+len(perspectives))
	for _, ds := range configEntries {
		names = append(names, ds.Name)
	}
	for _, e := range entries {
		names = append(names, e.Name)
	}
	for _, p := range perspectives {
		names = append(names, p.Name)
	}
	return Dataset{}, &NotFoundError{Name: name, Suggestions: suggest(name, names)}
}

// withCatalogDescription fills ds.Description from the catalog comment of its
// backing table when ds carries no authored or preamble description. SQL
// datasets and datasets that already have a description skip the catalog query.
func withCatalogDescription(ctx context.Context, client db.Client, ds Dataset) (Dataset, error) {
	if ds.Description != "" || ds.SQL != "" {
		return ds, nil
	}
	table := ds.Table
	if ds.Kind == KindPerspective && ds.ParentTable != "" {
		table = ds.ParentTable
	}
	if table == "" {
		return ds, nil
	}
	entries, err := client.ListTables(ctx)
	if err != nil {
		return Dataset{}, fmt.Errorf("list tables: %w", err)
	}
	ds.Description = descriptionFromEntries(entries, table)
	return ds, nil
}

// descriptionFromEntries returns the catalog description recorded for the
// entry named table, or "" when no such entry carries one.
func descriptionFromEntries(entries []db.TableEntry, table string) string {
	for _, e := range entries {
		if e.Name == table {
			return e.Description
		}
	}
	return ""
}

// scopedEntries flattens config datasets and their perspectives for datasource.
func scopedEntries(configDatasets []config.DatasetConfig, datasource string) ([]Dataset, []Dataset) {
	var entries, perspectives []Dataset
	for _, cd := range configDatasets {
		if cd.Datasource != "" && cd.Datasource != datasource {
			continue
		}
		kind := KindTable
		if cd.SQL != "" {
			kind = KindDataset
		}
		entries = append(entries, Dataset{Name: cd.Name, Description: effectiveDescription(cd), Table: cd.Table, SQL: cd.SQL, Kind: kind, Variables: variablesFromConfig(cd.Variables)})
		for _, p := range cd.Perspectives {
			perspectives = append(perspectives, perspectiveFromConfig(cd, p))
		}
	}
	return entries, perspectives
}

// only returns the single match or an AmbiguousError describing all of them.
func only(name string, matches []Dataset) (Dataset, error) {
	if len(matches) == 1 {
		return matches[0], nil
	}
	labels := make([]string, len(matches))
	for i, m := range matches {
		labels[i] = candidateLabel(m)
	}
	return Dataset{}, &AmbiguousError{Name: name, Candidates: labels}
}

// candidateLabel describes a dataset well enough to tell two same-named
// entries apart.
func candidateLabel(ds Dataset) string {
	switch ds.Kind {
	case KindDataset:
		return fmt.Sprintf("dataset %q (sql)", ds.Name)
	case KindPerspective:
		return fmt.Sprintf("perspective %q over %q", ds.Name, ds.ParentTable)
	default:
		if ds.Table != "" && ds.Table != ds.Name {
			return fmt.Sprintf("table %q (from %q)", ds.Name, ds.Table)
		}
		return fmt.Sprintf("table %q", ds.Name)
	}
}

// suggest returns up to three names close to name: a substring in either
// direction, or an edit distance of at most two. Exact duplicates collapse.
func suggest(name string, names []string) []string {
	lower := strings.ToLower(name)
	type scored struct {
		name     string
		distance int
	}
	var hits []scored
	seen := make(map[string]bool, len(names))
	for _, candidate := range names {
		if candidate == "" || candidate == name || seen[candidate] {
			continue
		}
		seen[candidate] = true
		lowerCandidate := strings.ToLower(candidate)
		distance := editDistance(lower, lowerCandidate)
		if distance <= 2 || strings.Contains(lowerCandidate, lower) || strings.Contains(lower, lowerCandidate) {
			hits = append(hits, scored{name: candidate, distance: distance})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].distance != hits[j].distance {
			return hits[i].distance < hits[j].distance
		}
		return hits[i].name < hits[j].name
	})
	const maxSuggestions = 3
	if len(hits) > maxSuggestions {
		hits = hits[:maxSuggestions]
	}
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.name
	}
	return out
}

// editDistance is the Levenshtein distance between two lower-cased names.
func editDistance(a, b string) int {
	ar, br := []rune(a), []rune(b)
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}
