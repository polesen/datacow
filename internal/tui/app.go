package tui

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/polesen/datacow/internal/core/completions"
	"github.com/polesen/datacow/internal/core/config"
	"github.com/polesen/datacow/internal/core/dataset"
	"github.com/polesen/datacow/internal/core/db"
	"github.com/polesen/datacow/internal/core/export"
	"github.com/polesen/datacow/internal/core/schema"
	"github.com/polesen/datacow/internal/tui/keys"
	"github.com/polesen/datacow/internal/tui/style"
	"github.com/polesen/datacow/internal/tui/views"
)

type screen int

const (
	screenDatasourcePicker screen = iota // datasource selection (multi-datasource mode)
	screenSplit                          // normal 3-pane split view
	screenQueryLog                       // full-screen query log overlay
	screenCellViewer                     // full-screen cell viewer overlay
	screenError                          // connection failed
	screenGoto                           // fuzzy goto dialog overlay
	screenHelp                           // full-screen keybinding reference overlay
	screenTableInfo                      // table info overlay
	screenServerInfo
	screenSQLEditor // SQL editor overlay for KindDataset
	screenPassword  // password prompt for a datasource with no credential
	screenVariables // query-variable prompt for a SQL dataset with unbound variables
	screenDatabasePicker
)

type focus int

const (
	focusTables     focus = iota // pane 1: table list (left)
	focusRowBrowser              // pane 2: row browser (right)
	focusSQL                     // pane 3: SQL log (bottom)
)

// sqlPaneContentH is the number of content lines in the SQL strip (excludes border).
const sqlPaneContentH = 3

// sqlPaneOuterH is the total rendered height of the SQL pane (border top + content + border bottom).
const sqlPaneOuterH = sqlPaneContentH + 2

// Config holds the startup configuration passed from cmd/main.go.
type Config struct {
	// ConnectionString is the raw DSN supplied via --connection-string.
	ConnectionString string

	Version string

	// ConfigDatasets are datasets loaded from the config file.
	ConfigDatasets []config.DatasetConfig

	// ActiveDatasource is the name of the active datasource (empty for --connection-string only).
	ActiveDatasource string

	// Datasources are all configured datasources, used when showing the picker.
	Datasources []config.DatasourceConfig

	// ConfigPath is the path of the config file that was loaded, or "" for zero-config mode.
	ConfigPath string

	// QueryLogSink receives every completed query when file query logging is on.
	QueryLogSink db.QuerySink

	// NoAsk disables the in-app password prompt, matching --no-ask.
	NoAsk bool

	// Trace receives credential-resolution lines for --debug-log. The App adds
	// the datasource name; lines never contain a secret.
	Trace func(string)

	// SchemaOnly limits every connection to schema and catalog statistics.
	// Row data is unavailable.
	SchemaOnly bool

	// SchemaQueryInterval is the explicit --schema-query-interval value, or
	// nil when the flag was not set.
	SchemaQueryInterval *time.Duration
}

// schemaCacheReadyMsg signals that the initial schema cache load completed.
type schemaCacheReadyMsg struct{}

// schemaCacheErrMsg signals that schema cache load failed.
type schemaCacheErrMsg struct{ Err error }

// schemaCacheRefreshedMsg signals that a ctrl+r refresh completed.
type schemaCacheRefreshedMsg struct{}

// datasetsReloadedMsg carries a freshly-loaded config dataset list after a perspective save.
type datasetsReloadedMsg struct{ datasets []config.DatasetConfig }

// passwordNeededMsg asks the App to open the password modal for a datasource
// whose server rejected an empty credential.
type passwordNeededMsg struct {
	name    string
	connStr string
}

// passwordTarget is where the modal's value should be sent.
type passwordTarget struct {
	name    string
	connStr string
}

// App is the root Bubble Tea model for Datacow.
type App struct {
	theme               *style.Theme
	cfg                 Config
	keys                keys.Map
	connLabel           string
	width               int
	height              int
	screen              screen
	screenBeforeOverlay screen
	helpReturn          screen
	focus               focus
	maximized           bool
	datasourcePicker    views.DatasourceListModel
	multiDatasource     bool
	pwPrompt            views.PasswordPromptModel
	pwTarget            passwordTarget
	variablesPrompt     views.VariablesPromptModel
	pendingDataset      dataset.Dataset
	pendingExport       bool
	connections         map[string]db.Client
	tableList           views.TableListModel
	rowBrowser          views.RowBrowserModel
	rowBrowserReady     bool
	cellViewer          views.CellViewerModel
	sqlPane             views.SQLPaneModel
	queryLogView        views.QueryLogView
	helpView            views.HelpOverlayView
	executor            *dataset.Executor
	exporter            *export.Exporter
	queryLog            *db.QueryLog
	appSpinner          spinner.Model
	initErr             error
	schemaCache         *schema.Cache
	gotoModel           views.GotoModel
	databasePicker      views.DatabasePickerModel
	tableInfoModel      views.TableInfoModel
	serverInfoModel     views.ServerInfoModel
	sqlEditor           views.SQLEditorModel
	statusMsg           string
	cacheLoading        bool
	schemaOnly          bool
	activeClient        db.Client
	activeResolver      *dataset.Resolver
	cacheInitCmd        tea.Cmd
	pageSizeRegistry    *views.PageSizeRegistry
	columnRegistry      *views.ColumnRegistry
}

// New creates a ready-to-run App.
// If client is nil or connErr is non-nil (and no multi-datasource config), the App shows the error screen.
func New(cfg Config, client db.Client, connErr error) *App {
	s := spinner.New()
	s.Spinner = spinner.MiniDot

	// Dark until the terminal reports otherwise; see the BackgroundColorMsg case.
	theme := style.New(true)

	a := &App{
		theme:       theme,
		cfg:         cfg,
		keys:        keys.Default(),
		connLabel:   parseConnLabel(cfg.ConnectionString),
		initErr:     connErr,
		appSpinner:  s,
		connections: make(map[string]db.Client),
	}
	a.helpView = views.NewHelpOverlayView(theme, a.keys)

	switch {
	case len(cfg.Datasources) > 1 && client == nil && connErr == nil:
		// Multi-datasource mode: show the picker first.
		a.datasourcePicker = views.NewDatasourceListModel(theme, a.keys, cfg.Datasources)
		a.multiDatasource = true
		a.connLabel = "select a datasource"
		a.screen = screenDatasourcePicker

	case client != nil && connErr == nil:
		// Single connection already established.
		a.cacheInitCmd = a.activateConnection(cfg.ActiveDatasource, client)
		a.screen = screenSplit
		a.focus = focusTables

	default:
		a.screen = screenError
	}

	return a
}

// activateConnection wires up the executor/resolver/tableList for an open connection.
// Returns a tea.Cmd that starts the schema cache load in the background.
func (a *App) activateConnection(name string, client db.Client) tea.Cmd {
	queryLog := db.NewQueryLog()
	tag := name
	if tag == "" {
		tag = a.connLabel
	}
	queryLog.Configure(tag, a.cfg.QueryLogSink)
	a.schemaOnly = a.schemaOnlyFor(name)
	var wrapped db.Client = db.NewRateLimitedClient(client, a.schemaQueryIntervalFor(name))
	if a.schemaOnly {
		wrapped = db.NewSchemaOnlyClient(wrapped)
	}
	lc := db.NewLoggingClient(wrapped, queryLog)
	resolver := dataset.NewResolver(lc, a.cfg.ConfigDatasets, name)
	executor := dataset.NewExecutor(lc)
	a.queryLog = queryLog
	a.queryLogView = views.NewQueryLogView(a.theme, a.keys, queryLog)
	a.executor = executor
	a.exporter = export.NewExporter(executor)
	a.schemaCache = schema.NewCache()
	a.pageSizeRegistry = views.NewPageSizeRegistry(50)
	a.columnRegistry = views.NewColumnRegistry()
	a.tableList = views.NewTableListModel(a.theme, a.keys, resolver, executor, lc, a.schemaCache).
		WithExport(a.exporter, a.columnRegistry)
	a.sqlPane = views.NewSQLPaneModel(a.theme, a.keys, queryLog)
	a.rowBrowserReady = false
	a.focus = focusTables
	if name != "" {
		a.connLabel = name
	}

	a.activeClient = lc
	a.activeResolver = resolver
	a.gotoModel = views.NewGotoModel(a.theme, a.schemaCache, a.cfg.Datasources)
	a.cacheLoading = true
	return a.cacheLoadCmd()
}

// cacheLoadCmd starts a background cache load and returns the appropriate message.
func (a *App) cacheLoadCmd() tea.Cmd {
	cache := a.schemaCache
	client := a.activeClient
	resolver := a.activeResolver
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := cache.Load(ctx, client, resolver); err != nil {
			return schemaCacheErrMsg{Err: err}
		}
		return schemaCacheReadyMsg{}
	}
}

// reloadDatasetsCmd re-reads the config file and returns the updated dataset list.
// Called after a perspective is saved so the table list reflects the new entry.
func (a *App) reloadDatasetsCmd() tea.Cmd {
	path := a.cfg.ConfigPath
	return func() tea.Msg {
		if path == "" {
			return datasetsReloadedMsg{datasets: nil}
		}
		cfg, err := config.Load(path)
		if err != nil {
			return datasetsReloadedMsg{datasets: nil}
		}
		return datasetsReloadedMsg{datasets: cfg.Datasets}
	}
}

// cacheRefreshCmd starts a background cache refresh.
func (a *App) cacheRefreshCmd() tea.Cmd {
	cache := a.schemaCache
	client := a.activeClient
	resolver := a.activeResolver
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := cache.Refresh(ctx, client, resolver); err != nil {
			return schemaCacheErrMsg{Err: err}
		}
		return schemaCacheRefreshedMsg{}
	}
}

// connectCmd fires an async connection attempt and returns the result as a message.
// An auth failure with no credential source becomes a request for the password
// modal, unless prompts are disabled.
func (a *App) connectCmd(name, connStr string) tea.Cmd {
	return func() tea.Msg {
		client, err := connectAndPing(connStr, a.connectOptions(name), nil)
		if err != nil {
			cred := a.credentialFor(name)
			if db.IsAuthError(err) && !db.PasswordAvailable(connStr, cred) && !a.cfg.NoAsk {
				return passwordNeededMsg{name: name, connStr: connStr}
			}
			return views.DatasourceErrorMsg{Name: name, Err: err}
		}
		return views.DatasourceConnectedMsg{Name: name, Client: client}
	}
}

// connectWithPasswordCmd retries a datasource connection with the value typed in
// the modal.
func (a *App) connectWithPasswordCmd(name, connStr, password string) tea.Cmd {
	return func() tea.Msg {
		client, err := connectAndPing(connStr, a.connectOptions(name), &password)
		if err != nil {
			return views.DatasourceErrorMsg{Name: name, Err: err}
		}
		return views.DatasourceConnectedMsg{Name: name, Client: client}
	}
}

func (a *App) connectOptions(name string) db.ConnectOptions {
	return db.ConnectOptions{
		Credential: a.credentialFor(name),
		TLS:        a.tlsFor(name),
		Trace:      a.traceFor(name),
	}
}

func (a *App) traceFor(name string) func(string) {
	if a.cfg.Trace == nil {
		return nil
	}
	return func(line string) { a.cfg.Trace(name + ": " + line) }
}

// connectAndPing opens a connection and proves it works before the picker reports
// success. A server that rejects the credential returns an auth error here rather
// than on the first query.
func connectAndPing(connStr string, opts db.ConnectOptions, password *string) (db.Client, error) {
	opts.Password = password
	client, err := db.ConnectWith(connStr, opts)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := client.Ping(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

// credentialFor returns the credential configuration for a named datasource, or
// the zero value when the name is not in the config.
func (a *App) credentialFor(name string) db.CredentialSource {
	for _, ds := range a.cfg.Datasources {
		if ds.Name == name {
			return db.CredentialSource{
				Env:     ds.PasswordEnv,
				File:    ds.PasswordFile,
				Keyring: ds.PasswordKeyring,
				Helper:  ds.CredentialHelper,
			}
		}
	}
	return db.CredentialSource{}
}

func (a *App) schemaOnlyFor(name string) bool {
	return a.cfg.SchemaOnly || config.SchemaOnlyDatasource(a.cfg.Datasources, name)
}

func (a *App) schemaQueryIntervalFor(name string) time.Duration {
	if a.cfg.SchemaQueryInterval != nil {
		return *a.cfg.SchemaQueryInterval
	}
	if interval, ok := config.SchemaQueryIntervalDatasource(a.cfg.Datasources, name); ok {
		return interval
	}
	return 0
}

// tlsFor returns the transport policy for a named datasource, or nil.
func (a *App) tlsFor(name string) *db.TLSConfig {
	for _, ds := range a.cfg.Datasources {
		if ds.Name == name {
			return tlsOptions(ds.TLS)
		}
	}
	return nil
}

func tlsOptions(c *config.TLSConfig) *db.TLSConfig {
	if c == nil {
		return nil
	}
	return &db.TLSConfig{
		Mode:       db.TLSMode(c.Mode),
		RootCert:   c.RootCert,
		ClientCert: c.ClientCert,
		ClientKey:  c.ClientKey,
		ServerName: c.ServerName,
	}
}

// Close releases all open database connections managed by the App.
func (a *App) Close() {
	for _, client := range a.connections {
		_ = client.Close()
	}
}

// openRowBrowser builds the row browser for ds, switches to the split view, and
// returns the command that starts its first query. Callers that still need to
// collect query variables must go through openDatasetOrPrompt.
func (a *App) openRowBrowser(ds dataset.Dataset) tea.Cmd {
	if a.schemaOnly {
		a.statusMsg = db.ErrSchemaOnly.Error()
		return nil
	}
	a.rowBrowser = views.NewRowBrowserModelWithColumns(a.theme, a.keys, a.executor, a.exporter, ds, a.pageSizeRegistry, a.schemaCache, a.columnRegistry).
		WithConfigPath(a.cfg.ConfigPath, a.cfg.ActiveDatasource)
	sizeMsg := tea.WindowSizeMsg{Width: a.rightInnerW(), Height: a.modelH()}
	a.rowBrowser, _ = a.rowBrowser.Update(sizeMsg)
	a.rowBrowserReady = true
	a.screen = screenSplit
	a.focus = focusRowBrowser
	return a.rowBrowser.Init()
}

// openDatasetOrPrompt opens a SQL dataset through the variable prompt when its
// SQL references any :name variable, with declared defaults prefilled so they
// can be accepted or overridden. A dataset with no variables goes straight into
// the row browser.
func (a *App) openDatasetOrPrompt(ds dataset.Dataset) tea.Cmd {
	if a.schemaOnly {
		a.statusMsg = db.ErrSchemaOnly.Error()
		return nil
	}
	if ds.Kind == dataset.KindDataset {
		vars := ds.QueryVariables()
		if len(vars) > 0 {
			a.screenBeforeOverlay = screenSplit
			a.pendingDataset = ds
			a.pendingExport = false
			a.variablesPrompt = views.NewVariablesPromptModel(a.theme, vars, a.width, a.contentHeight())
			var focusCmd tea.Cmd
			a.variablesPrompt, focusCmd = a.variablesPrompt.Focus()
			a.screen = screenVariables
			return focusCmd
		}
	}
	return a.openRowBrowser(ds)
}

// Init implements tea.Model.
func (a *App) Init() tea.Cmd {
	cmds := []tea.Cmd{a.appSpinner.Tick, tea.RequestBackgroundColor}
	if a.screen == screenSplit {
		cmds = append(cmds, a.tableList.Init())
		if a.cacheInitCmd != nil {
			cmds = append(cmds, a.cacheInitCmd)
		}
	}
	return tea.Batch(cmds...)
}

// ---- Sizing helpers ----

// contentHeight is total lines available between header and status bar.
func (a *App) contentHeight() int {
	h := a.height - 2 // header (1) + status bar (1)
	if h < 0 {
		h = 0
	}
	return h
}

// topSectionOuterH is the height allocated to the left+right panel row.
func (a *App) topSectionOuterH() int {
	h := a.contentHeight() - sqlPaneOuterH
	if h < 4 {
		h = 4
	}
	return h
}

// modelH is the height given to each model's View (topSectionOuterH minus top and bottom borders).
func (a *App) modelH() int {
	h := a.topSectionOuterH() - 2
	if h < 1 {
		h = 1
	}
	return h
}

func (a *App) leftOuterW() int {
	w := a.width * 28 / 100
	if w < 20 {
		w = 20
	}
	return w
}

func (a *App) leftInnerW() int {
	w := a.leftOuterW() - 2
	if w < 1 {
		w = 1
	}
	return w
}

func (a *App) rightOuterW() int { return a.width - a.leftOuterW() }

func (a *App) rightInnerW() int {
	w := a.rightOuterW() - 2
	if w < 1 {
		w = 1
	}
	return w
}

func (a *App) sqlInnerW() int {
	w := a.width - 2
	if w < 1 {
		w = 1
	}
	return w
}

func (a *App) maximizedPanelH() int {
	h := a.contentHeight() - 2
	if h < 1 {
		h = 1
	}
	return h
}

func (a *App) maximizedPanelInnerW() int {
	w := a.width - 2
	if w < 1 {
		w = 1
	}
	return w
}

func (a *App) pushNormalSizes() {
	a.tableList, _ = a.tableList.Update(
		tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
	if a.rowBrowserReady {
		a.rowBrowser, _ = a.rowBrowser.Update(
			tea.WindowSizeMsg{Width: a.rightInnerW(), Height: a.modelH()})
	}
	a.sqlPane, _ = a.sqlPane.Update(
		tea.WindowSizeMsg{Width: a.sqlInnerW(), Height: sqlPaneContentH})
}

func (a *App) pushMaximizedSizes() {
	switch a.focus {
	case focusTables:
		a.tableList, _ = a.tableList.Update(
			tea.WindowSizeMsg{Width: a.maximizedPanelInnerW(), Height: a.maximizedPanelH()})
	case focusRowBrowser:
		if a.rowBrowserReady {
			a.rowBrowser, _ = a.rowBrowser.Update(
				tea.WindowSizeMsg{Width: a.maximizedPanelInnerW(), Height: a.maximizedPanelH()})
		}
	}
}

// Update implements tea.Model.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	// Always advance the spinner and sync its frame to the query log view.
	if tickMsg, ok := msg.(spinner.TickMsg); ok {
		a.appSpinner, cmd = a.appSpinner.Update(tickMsg)
		if a.queryLog != nil {
			a.queryLogView = a.queryLogView.SetSpinChar(a.appSpinner.View())
		}
		a.tableList, _ = a.tableList.Update(msg)
		if a.rowBrowserReady {
			a.rowBrowser, _ = a.rowBrowser.Update(msg)
		}
		if a.screen == screenTableInfo {
			a.tableInfoModel.SetSpinChar(a.appSpinner.View())
		}
		if a.screen == screenServerInfo {
			a.serverInfoModel.SetSpinChar(a.appSpinner.View())
		}
		return a, cmd
	}

	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		a.theme.Apply(msg.IsDark())
		return a, nil

	case tea.KeyPressMsg:
		if a.screen == screenPassword {
			switch {
			case msg.String() == "ctrl+c":
				return a, tea.Quit
			case key.Matches(msg, a.keys.Back):
				a.datasourcePicker, _ = a.datasourcePicker.Update(views.DatasourceCancelledMsg{Name: a.pwTarget.name})
				a.screen = screenDatasourcePicker
				return a, nil
			case msg.String() == "enter":
				password := a.pwPrompt.Value()
				if password == "" {
					return a, nil
				}
				a.screen = screenDatasourcePicker
				a.statusMsg = "connecting…"
				return a, a.connectWithPasswordCmd(a.pwTarget.name, a.pwTarget.connStr, password)
			default:
				a.pwPrompt, cmd = a.pwPrompt.Update(msg)
				return a, cmd
			}
		}

		if a.screen == screenVariables {
			if msg.String() == "ctrl+c" {
				return a, tea.Quit
			}
			a.variablesPrompt, cmd = a.variablesPrompt.Update(msg)
			switch {
			case a.variablesPrompt.IsCancelled():
				a.pendingExport = false
				a.screen = screenSplit
				a.focus = focusTables
				a.tableList, cmd = a.tableList.OnFocusGained()
				return a, cmd
			case a.variablesPrompt.IsSubmitted():
				ds := a.pendingDataset
				ds.Params = a.variablesPrompt.Values()
				if a.pendingExport {
					a.pendingExport = false
					a.screen = screenSplit
					a.focus = focusTables
					a.tableList = a.tableList.OpenExportMenu(ds)
					return a, nil
				}
				return a, a.openRowBrowser(ds)
			default:
				return a, cmd
			}
		}

		// Clear any sticky status message as soon as the user presses a key.
		a.statusMsg = ""

		// Whether a text field is capturing keys: the table-list filter, the row
		// browser's modal fields, or a whole screen that is one input. Global
		// shortcuts — quit included — must not fire while one of these is active,
		// or "q" would quit from inside a query.
		inModalInput := a.textInputActive()

		if !inModalInput && key.Matches(msg, a.keys.Quit) {
			if a.rowBrowserReady {
				a.rowBrowser.CancelExport()
			}
			a.tableList.CancelExport()
			return a, tea.Quit
		}

		// ctrl+p: open goto dialog from any screen with an active connection.
		if !inModalInput && key.Matches(msg, a.keys.Goto) &&
			a.screen != screenDatasourcePicker &&
			a.screen != screenGoto &&
			a.schemaCache != nil {
			a.screenBeforeOverlay = a.screen
			a.screen = screenGoto
			a.gotoModel, _ = a.gotoModel.Update(
				tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
			var focusCmd tea.Cmd
			a.gotoModel, focusCmd = a.gotoModel.Focus()
			return a, focusCmd
		}

		// ctrl+r: trigger schema refresh when a connection is active.
		if !inModalInput && key.Matches(msg, a.keys.Refresh) &&
			a.schemaCache != nil &&
			!a.cacheLoading &&
			a.screen != screenDatasourcePicker {
			a.cacheLoading = true
			return a, a.cacheRefreshCmd()
		}

		// Esc from goto dialog: close without navigating.
		if a.screen == screenGoto && key.Matches(msg, a.keys.Back) {
			a.screen = a.screenBeforeOverlay
			return a, nil
		}

		if a.screen == screenDatabasePicker && key.Matches(msg, a.keys.Back) {
			a.screen = a.screenBeforeOverlay
			return a, nil
		}

		// Query log overlay toggle — only available when in split view.
		if a.screen == screenSplit || a.screen == screenQueryLog {
			if !inModalInput && key.Matches(msg, a.keys.QueryLog) {
				if a.screen == screenQueryLog {
					a.screen = a.screenBeforeOverlay
				} else {
					a.screenBeforeOverlay = a.screen
					a.screen = screenQueryLog
					a.queryLogView, _ = a.queryLogView.Update(
						tea.WindowSizeMsg{Width: a.width - 1, Height: a.contentHeight()})
				}
				return a, nil
			}
			if a.screen == screenQueryLog && key.Matches(msg, a.keys.Back) {
				a.screen = a.screenBeforeOverlay
				return a, nil
			}
		}

		// Help is reachable from every screen that has no focused text input.
		if !inModalInput && key.Matches(msg, a.keys.Help) &&
			(a.screen == screenHelp || helpReachable(a.screen)) {
			if a.screen == screenHelp {
				a.screen = a.helpReturn
			} else {
				// Keep its own return slot: opening help from the query log must
				// not overwrite where the query log itself returns to.
				a.helpReturn = a.screen
				a.screen = screenHelp
			}
			return a, nil
		}
		if a.screen == screenHelp && key.Matches(msg, a.keys.Back) {
			a.screen = a.helpReturn
			return a, nil
		}

		// Table info overlay — only when split view, table list focused, KindTable selected.
		if a.screen == screenSplit && a.focus == focusTables && !inModalInput && key.Matches(msg, a.keys.TableInfo) {
			if ds := a.tableList.SelectedDataset(); ds != nil && ds.Kind == dataset.KindTable {
				a.tableInfoModel = views.NewTableInfoModel(a.theme)
				a.tableInfoModel.SetSize(a.width, a.contentHeight())
				a.screenBeforeOverlay = a.screen
				a.screen = screenTableInfo
				return a, a.tableInfoModel.Load(a.activeClient, ds.Table)
			}
			return a, nil
		}
		if a.screen == screenTableInfo {
			if key.Matches(msg, a.keys.TableInfo) || key.Matches(msg, a.keys.Back) {
				a.screen = a.screenBeforeOverlay
				return a, nil
			}
		}

		if a.screen == screenSplit && !inModalInput && key.Matches(msg, a.keys.ServerInfo) && a.activeClient != nil {
			a.serverInfoModel = views.NewServerInfoModel(a.theme, a.keys)
			a.serverInfoModel.SetSize(a.width, a.contentHeight())
			a.serverInfoModel.SetSpinChar(a.appSpinner.View())
			a.screenBeforeOverlay = a.screen
			a.screen = screenServerInfo
			return a, a.serverInfoModel.Load(a.activeClient)
		}
		if a.screen == screenServerInfo && !a.serverInfoModel.FilterInputActive() &&
			(!a.serverInfoModel.FilterActive() || !key.Matches(msg, a.keys.Back)) {
			if key.Matches(msg, a.keys.ServerInfo) || key.Matches(msg, a.keys.Back) {
				a.screen = a.screenBeforeOverlay
				return a, nil
			}
		}

		if a.screen == screenSplit && a.focus == focusTables && !inModalInput &&
			key.Matches(msg, a.keys.DatabaseScope) && len(a.tableList.Groups()) > 0 {
			a.databasePicker = views.NewDatabasePickerModel(a.theme, a.tableList.Groups(), a.tableList.Scope(), a.tableList.TableCount())
			a.screenBeforeOverlay = screenSplit
			a.screen = screenDatabasePicker
			a.databasePicker, _ = a.databasePicker.Update(
				tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
			var focusCmd tea.Cmd
			a.databasePicker, focusCmd = a.databasePicker.Focus()
			return a, focusCmd
		}

		if a.screen == screenSplit {
			tableListBlocksKeys := a.focus == focusTables && a.tableList.BlocksGlobalKeys()
			if !inModalInput {
				switch {
				case key.Matches(msg, a.keys.Pane1):
					a.focus = focusTables
					if a.maximized {
						a.pushMaximizedSizes()
					}
					a.tableList, cmd = a.tableList.OnFocusGained()
					return a, cmd
				case key.Matches(msg, a.keys.Pane2):
					a.focus = focusRowBrowser
					if a.maximized {
						a.pushMaximizedSizes()
					}
					if a.rowBrowserReady {
						a.rowBrowser, cmd = a.rowBrowser.OnFocusGained()
					}
					return a, cmd
				case key.Matches(msg, a.keys.Pane3):
					if a.maximized {
						a.maximized = false
						a.pushNormalSizes()
					}
					a.focus = focusSQL
					return a, nil
				}
			}

			if !inModalInput && key.Matches(msg, a.keys.Maximize) {
				if a.focus == focusSQL {
					a.screenBeforeOverlay = a.screen
					a.screen = screenQueryLog
					a.queryLogView, _ = a.queryLogView.Update(
						tea.WindowSizeMsg{Width: a.width - 1, Height: a.contentHeight()})
					return a, nil
				}
				a.maximized = !a.maximized
				if a.maximized {
					a.pushMaximizedSizes()
				} else {
					a.pushNormalSizes()
				}
				return a, nil
			}

			if key.Matches(msg, a.keys.SwitchFocus) {
				if !tableListBlocksKeys &&
					(!a.rowBrowserReady || a.focus != focusRowBrowser || !a.rowBrowser.NeedsTabKey()) {
					a.focus = focus((int(a.focus) + 1) % 3)
					if a.focus == focusTables {
						a.tableList, cmd = a.tableList.OnFocusGained()
					} else if a.focus == focusRowBrowser && a.rowBrowserReady {
						a.rowBrowser, cmd = a.rowBrowser.OnFocusGained()
					}
					return a, cmd
				}
			}

			if key.Matches(msg, a.keys.SwitchFocusBack) {
				if !tableListBlocksKeys &&
					(!a.rowBrowserReady || a.focus != focusRowBrowser || !a.rowBrowser.NeedsTabKey()) {
					a.focus = focus((int(a.focus) + 2) % 3)
					if a.focus == focusTables {
						a.tableList, cmd = a.tableList.OnFocusGained()
					} else if a.focus == focusRowBrowser && a.rowBrowserReady {
						a.rowBrowser, cmd = a.rowBrowser.OnFocusGained()
					}
					return a, cmd
				}
			}

			// Right on a collapsed, expandable table-list row expands the tree
			// instead of drilling; Right on an already-expanded row (or Enter)
			// drills into the row browser.
			if a.focus == focusTables && key.Matches(msg, a.keys.Right) &&
				a.tableList.FocusedExpandable() && !a.tableList.FocusedExpanded() {
				a.tableList, cmd = a.tableList.Update(msg)
				return a, cmd
			}
			if !inModalInput && a.focus == focusTables && a.tableList.FocusedGroup() &&
				(key.Matches(msg, a.keys.Enter) || key.Matches(msg, a.keys.Right)) {
				a.tableList, cmd = a.tableList.Update(msg)
				return a, cmd
			}

			if !inModalInput && a.focus == focusTables && (key.Matches(msg, a.keys.Enter) || key.Matches(msg, a.keys.Right)) {
				if ds := a.tableList.SelectedDataset(); ds != nil {
					return a, a.openDatasetOrPrompt(*ds)
				}
				return a, nil
			}

			// Left from row browser at column 0 with no modal/drill → focus table list.
			if a.focus == focusRowBrowser && key.Matches(msg, a.keys.Left) &&
				a.rowBrowserReady && !a.rowBrowser.NeedsBackKey() &&
				a.rowBrowser.ColCursor() == 0 {
				a.focus = focusTables
				a.tableList, cmd = a.tableList.OnFocusGained()
				return a, cmd
			}

			// Esc from row browser with nothing to collapse → exit maximized or focus table list.
			if a.focus == focusRowBrowser && key.Matches(msg, a.keys.Back) &&
				a.rowBrowserReady && !a.rowBrowser.NeedsBackKey() {
				if a.maximized {
					a.maximized = false
					a.pushNormalSizes()
				} else {
					a.focus = focusTables
					a.tableList, cmd = a.tableList.OnFocusGained()
				}
				return a, cmd
			}

			// Esc from table list while filter is active → handled by tableList.Update below.
			// Only intercept if no filter is active.
			if a.focus == focusTables && key.Matches(msg, a.keys.Back) && !a.tableList.FilterActive() && a.tableList.Scope() == "" {
				// Esc from table list while maximized → restore split.
				if a.maximized {
					a.maximized = false
					a.pushNormalSizes()
					return a, nil
				}
				// Esc from table list in multi-datasource mode → back to picker.
				if a.multiDatasource {
					a.screen = screenDatasourcePicker
					return a, nil
				}
			}
		}

	case views.ExportRequestedMsg:
		if a.schemaOnly {
			a.statusMsg = db.ErrSchemaOnly.Error()
			return a, nil
		}
		ds := msg.Dataset
		if ds.Kind == dataset.KindDataset && len(ds.QueryVariables()) > 0 {
			a.screenBeforeOverlay = screenSplit
			a.pendingDataset = ds
			a.pendingExport = true
			a.variablesPrompt = views.NewVariablesPromptModel(a.theme, ds.QueryVariables(), a.width, a.contentHeight())
			var focusCmd tea.Cmd
			a.variablesPrompt, focusCmd = a.variablesPrompt.Focus()
			a.screen = screenVariables
			return a, focusCmd
		}
		a.tableList = a.tableList.OpenExportMenu(ds)
		a.focus = focusTables
		return a, nil

	case views.OpenCellViewerMsg:
		cv := views.NewCellViewerModel(a.theme, a.keys, msg)
		cv, _ = cv.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
		a.cellViewer = cv
		a.screenBeforeOverlay = a.screen
		a.screen = screenCellViewer
		return a, nil

	case views.CloseCellViewerMsg:
		a.screen = a.screenBeforeOverlay
		return a, nil

	case views.OpenSQLEditorMsg:
		var completer *completions.Completer
		if a.schemaCache != nil && a.activeClient != nil {
			completer = completions.New(a.schemaCache.Tables(), a.activeClient.Dialect())
		}
		a.sqlEditor = views.NewSQLEditorModel(a.theme, msg.Dataset, completer, a.cfg.ConfigPath).
			SetSize(a.width, a.contentHeight())
		a.screenBeforeOverlay = a.screen
		a.screen = screenSQLEditor
		return a, nil

	case views.DatasetSQLSavedMsg:
		a.screen = a.screenBeforeOverlay
		a.statusMsg = "Saved to " + msg.Path
		savedName := msg.DatasetName
		savedSQL := msg.SQL
		var reloadRowBrowserCmd tea.Cmd
		if a.rowBrowserReady && a.rowBrowser.DatasetName() == savedName &&
			a.rowBrowser.DatasetKind() == dataset.KindDataset {
			a.rowBrowser, reloadRowBrowserCmd = a.rowBrowser.ReloadWithSQL(savedSQL)
		}
		return a, tea.Batch(a.reloadDatasetsCmd(), reloadRowBrowserCmd)

	case views.GotoSelectedMsg:
		a.screen = a.screenBeforeOverlay
		if msg.Datasource != "" {
			// Find the connection string for this datasource and emit DatasourceSelectMsg.
			for _, ds := range a.cfg.Datasources {
				if ds.Name == msg.Datasource {
					return a, func() tea.Msg {
						return views.DatasourceSelectMsg{
							Name:             ds.Name,
							ConnectionString: ds.ConnectionString,
						}
					}
				}
			}
			return a, nil
		}
		if msg.Dataset != nil {
			a.tableList, _ = a.tableList.SelectByName(msg.Dataset.Name)
			return a, a.openDatasetOrPrompt(*msg.Dataset)
		}
		return a, nil

	case views.DatabaseScopeSelectedMsg:
		a.screen = a.screenBeforeOverlay
		a.tableList = a.tableList.SetScope(msg.Scope)
		return a, nil

	case schemaCacheReadyMsg:
		a.cacheLoading = false
		var cacheCmd tea.Cmd
		a.tableList, cacheCmd = a.tableList.OnCacheReady()
		return a, cacheCmd

	case schemaCacheErrMsg:
		a.cacheLoading = false
		return a, nil

	case schemaCacheRefreshedMsg:
		a.cacheLoading = false
		return a, nil

	// These messages are async results from table list background operations.
	// Route them directly to the table list regardless of which pane has focus,
	// so that a reload triggered while the row browser is focused still completes.
	case views.TablesLoadedMsg, views.ExpansionLoadedMsg, views.IndexesLoadedMsg:
		var tableCmd tea.Cmd
		a.tableList, tableCmd = a.tableList.Update(msg)
		return a, tableCmd

	// Info overlay loads can land while help or goto has replaced the overlay
	// on screen. Deliver them to their models regardless of the current
	// screen, or the overlay would stay in its loading state.
	case views.ServerInfoLoadedMsg:
		a.serverInfoModel, _ = a.serverInfoModel.Update(msg)
		return a, nil

	case views.TableStatsLoadedMsg:
		a.tableInfoModel, _ = a.tableInfoModel.Update(msg)
		return a, nil

	case views.PerspectiveSavedMsg:
		if a.cfg.ConfigPath == "" {
			a.cfg.ConfigPath = msg.Path
		}
		// Update the row browser's config path so subsequent saves use the same file.
		if a.rowBrowserReady {
			a.rowBrowser = a.rowBrowser.UpdateConfigPath(a.cfg.ConfigPath)
		}
		// Reload config and refresh the dataset list.
		return a, a.reloadDatasetsCmd()

	case datasetsReloadedMsg:
		a.cfg.ConfigDatasets = msg.datasets
		newResolver := dataset.NewResolver(a.activeClient, msg.datasets, a.cfg.ActiveDatasource)
		a.activeResolver = newResolver
		var reloadCmd tea.Cmd
		a.tableList, reloadCmd = a.tableList.Reload(newResolver)
		return a, reloadCmd

	case views.DatasourceSelectMsg:
		if existing, ok := a.connections[msg.Name]; ok {
			// Reuse the existing open connection.
			cacheCmd := a.activateConnection(msg.Name, existing)
			a.tableList, _ = a.tableList.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
			a.sqlPane, _ = a.sqlPane.Update(tea.WindowSizeMsg{Width: a.sqlInnerW(), Height: sqlPaneContentH})
			a.screen = screenSplit
			return a, tea.Batch(a.tableList.Init(), cacheCmd)
		}
		// Begin async connect and update picker status.
		connecting := views.DatasourceConnectingMsg{Name: msg.Name}
		a.datasourcePicker, _ = a.datasourcePicker.Update(connecting)
		return a, a.connectCmd(msg.Name, msg.ConnectionString)

	case views.DatasourceConnectedMsg:
		a.connections[msg.Name] = msg.Client
		a.datasourcePicker, _ = a.datasourcePicker.Update(msg)
		cacheCmd := a.activateConnection(msg.Name, msg.Client)
		// Push current terminal size into the freshly created components — no
		// new WindowSizeMsg arrives just because the screen transitions.
		a.tableList, _ = a.tableList.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
		a.sqlPane, _ = a.sqlPane.Update(tea.WindowSizeMsg{Width: a.sqlInnerW(), Height: sqlPaneContentH})
		a.screen = screenSplit
		return a, tea.Batch(a.tableList.Init(), cacheCmd)

	case views.DatasourceErrorMsg:
		a.datasourcePicker, _ = a.datasourcePicker.Update(msg)
		return a, nil

	case passwordNeededMsg:
		a.pwPrompt = views.NewPasswordPrompt(a.theme, msg.name, a.width, a.contentHeight())
		a.pwPrompt, cmd = a.pwPrompt.Focus()
		a.pwTarget = passwordTarget(msg)
		a.screen = screenPassword
		return a, cmd

	case tea.WindowSizeMsg:
		a.width = msg.Width
		a.height = msg.Height
		a.datasourcePicker, _ = a.datasourcePicker.Update(tea.WindowSizeMsg{Width: a.leftInnerW(), Height: a.modelH()})
		a.pushNormalSizes()
		if a.maximized {
			a.pushMaximizedSizes()
		}
		if a.screen == screenQueryLog {
			a.queryLogView, _ = a.queryLogView.Update(tea.WindowSizeMsg{Width: a.width - 1, Height: a.contentHeight()})
		}
		if a.screen == screenCellViewer {
			a.cellViewer, _ = a.cellViewer.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
		}
		a.gotoModel, _ = a.gotoModel.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
		a.databasePicker, _ = a.databasePicker.Update(tea.WindowSizeMsg{Width: a.width, Height: a.contentHeight()})
		a.helpView.SetSize(a.width, a.contentHeight())
		a.tableInfoModel.SetSize(a.width, a.contentHeight())
		a.serverInfoModel.SetSize(a.width, a.contentHeight())
		if a.screen == screenSQLEditor {
			a.sqlEditor = a.sqlEditor.SetSize(a.width, a.contentHeight())
		}
		if a.screen == screenPassword {
			a.pwPrompt = a.pwPrompt.Resize(a.width, a.contentHeight())
		}
		if a.screen == screenVariables {
			a.variablesPrompt = a.variablesPrompt.Resize(a.width, a.contentHeight())
		}
		return a, nil
	}

	// Route remaining messages to the active screen/pane.
	switch a.screen {
	case screenDatasourcePicker:
		a.datasourcePicker, cmd = a.datasourcePicker.Update(msg)
	case screenSplit:
		switch a.focus {
		case focusTables:
			a.tableList, cmd = a.tableList.Update(msg)
		case focusRowBrowser:
			if a.rowBrowserReady {
				a.rowBrowser, cmd = a.rowBrowser.Update(msg)
			}
		case focusSQL:
			a.sqlPane, cmd = a.sqlPane.Update(msg)
		}
	case screenQueryLog:
		a.queryLogView, cmd = a.queryLogView.Update(msg)
	case screenCellViewer:
		a.cellViewer, cmd = a.cellViewer.Update(msg)
	case screenGoto:
		a.gotoModel, cmd = a.gotoModel.Update(msg)
	case screenDatabasePicker:
		a.databasePicker, cmd = a.databasePicker.Update(msg)
	case screenHelp:
		// static overlay — no message routing needed
	case screenTableInfo:
		a.tableInfoModel, cmd = a.tableInfoModel.Update(msg)
	case screenServerInfo:
		a.serverInfoModel, cmd = a.serverInfoModel.Update(msg)
	case screenSQLEditor:
		a.sqlEditor, cmd = a.sqlEditor.Update(msg)
		if a.sqlEditor.IsCancelled() {
			a.screen = a.screenBeforeOverlay
		}
	case screenPassword:
		a.pwPrompt, cmd = a.pwPrompt.Update(msg)
	case screenVariables:
		a.variablesPrompt, cmd = a.variablesPrompt.Update(msg)
	}

	return a, cmd
}

// View implements tea.Model. Bubble Tea v2 takes terminal state from the view
// rather than from program options, so the alternate screen and window title are
// declared here and follow whatever screen the app is on.
func (a *App) View() tea.View {
	v := tea.NewView(a.render())
	v.AltScreen = true
	v.WindowTitle = "datacow " + a.cfg.Version
	v.Cursor = a.screenCursor()
	return v
}

// screenCursor maps the focused view's cursor into the frame. The header is row
// 0, so panel content starts one row lower and one column inside its border.
func (a *App) screenCursor() *tea.Cursor {
	if a.width == 0 {
		return nil
	}
	switch a.screen {
	case screenSplit:
		switch a.focus {
		case focusTables:
			return views.OffsetCursor(a.tableList.InputCursor(), 1, 2)
		case focusRowBrowser:
			if !a.rowBrowserReady {
				return nil
			}
			if a.maximized {
				return views.OffsetCursor(a.rowBrowser.InputCursor(), 1, 2)
			}
			return views.OffsetCursor(a.rowBrowser.InputCursor(), a.leftOuterW()+1, 2)
		}
	case screenCellViewer:
		return views.OffsetCursor(a.cellViewer.InputCursor(), 0, 1)
	case screenServerInfo:
		return views.OffsetCursor(a.serverInfoModel.InputCursor(), 0, 1)
	case screenGoto:
		return views.OffsetCursor(a.gotoModel.InputCursor(), 0, 1)
	case screenDatabasePicker:
		return views.OffsetCursor(a.databasePicker.InputCursor(), 0, 1)
	case screenSQLEditor:
		return views.OffsetCursor(a.sqlEditor.InputCursor(), 0, 1)
	case screenPassword:
		return views.OffsetCursor(a.pwPrompt.InputCursor(), 0, 1)
	case screenVariables:
		return views.OffsetCursor(a.variablesPrompt.InputCursor(), 0, 1)
	}
	return nil
}

func (a *App) render() string {
	if a.width == 0 {
		return ""
	}
	header := a.renderHeader()
	statusBar := a.renderStatusBar()
	content := a.renderContent()
	return lipgloss.JoinVertical(lipgloss.Left, header, content, statusBar)
}

func (a *App) renderHeader() string {
	title := a.theme.HeaderTitle.Render(fmt.Sprintf("datacow %s", a.cfg.Version))
	label := a.connLabel
	if a.schemaOnly {
		label += " schema-only"
	}
	connInfo := a.theme.HeaderMeta.Render(label)
	gap := a.width - lipgloss.Width(title) - lipgloss.Width(connInfo)
	if gap < 0 {
		gap = 0
	}
	fill := a.theme.HeaderFill.Render(strings.Repeat(" ", gap))
	return lipgloss.JoinHorizontal(lipgloss.Top, title, fill, connInfo)
}

func (a *App) renderContent() string {
	switch a.screen {
	case screenDatasourcePicker:
		return a.renderDatasourcePicker()
	case screenSplit:
		if a.maximized {
			return a.renderMaximizedContent()
		}
		return a.renderSplitContent()
	case screenQueryLog:
		leftPad := lipgloss.NewStyle().PaddingLeft(1)
		return leftPad.Render(a.queryLogView.View())
	case screenCellViewer:
		return a.renderCellViewer()
	case screenGoto:
		return a.gotoModel.View()
	case screenDatabasePicker:
		return a.databasePicker.View()
	case screenHelp:
		return a.helpView.View()
	case screenTableInfo:
		return a.tableInfoModel.View()
	case screenServerInfo:
		return a.serverInfoModel.View()
	case screenSQLEditor:
		return a.sqlEditor.View()
	case screenPassword:
		return a.pwPrompt.View()
	case screenVariables:
		return a.variablesPrompt.View()
	case screenError:
		var msg string
		if a.initErr != nil {
			msg = a.theme.Error.Render("Connection error: " + a.initErr.Error())
		} else {
			msg = a.theme.Error.Render("No connection. Use --connection-string to connect.")
		}
		return a.theme.Content.Width(a.width).Height(a.contentHeight()).Render(msg)
	}
	return ""
}

func (a *App) renderDatasourcePicker() string {
	topH := a.topSectionOuterH()
	topRow := lipgloss.JoinHorizontal(lipgloss.Top,
		a.renderPanel("Datasources", true, a.leftOuterW(), topH, a.datasourcePicker.View()),
		a.renderPanel("", false, a.rightOuterW(), topH,
			a.theme.Muted.Render("\n  Select a datasource\n  to browse its data.")),
	)
	sqlBox := a.renderPanel("", false, a.width, sqlPaneOuterH, "")
	return lipgloss.JoinVertical(lipgloss.Left, topRow, sqlBox)
}

func (a *App) renderSplitContent() string {
	topH := a.topSectionOuterH()

	rowBrowserTitle := "2 Row Browser"
	if a.rowBrowserReady {
		rowBrowserTitle = "2 " + a.rowBrowser.DatasetName()
	}

	topRow := lipgloss.JoinHorizontal(lipgloss.Top,
		a.renderPanel("1 Tables", a.focus == focusTables, a.leftOuterW(), topH, a.tableList.View()),
		a.renderPanel(rowBrowserTitle, a.focus == focusRowBrowser, a.rightOuterW(), topH, a.renderRightPane()),
	)
	sqlBox := a.renderPanel("3 SQL", a.focus == focusSQL, a.width, sqlPaneOuterH,
		a.sqlPane.SetFocused(a.focus == focusSQL).View())
	return lipgloss.JoinVertical(lipgloss.Left, topRow, sqlBox)
}

func (a *App) renderMaximizedContent() string {
	switch a.focus {
	case focusTables:
		return a.renderPanel("1 Tables", true, a.width, a.contentHeight(), a.tableList.View())
	case focusRowBrowser:
		title := "2 Row Browser"
		if a.rowBrowserReady {
			title = "2 " + a.rowBrowser.DatasetName()
		}
		return a.renderPanel(title, true, a.width, a.contentHeight(), a.renderRightPane())
	default:
		return a.renderSplitContent()
	}
}

func (a *App) renderRightPane() string {
	if !a.rowBrowserReady {
		return a.theme.Muted.Render("  Select a table with ↵ or → or press 1")
	}
	return a.rowBrowser.View()
}

func (a *App) renderCellViewer() string {
	// Cell viewer owns its own border, title, content, and footer.
	// It receives the full available space and renders exactly that many lines.
	return a.cellViewer.View()
}

// renderPanel builds a rounded-border panel with the title embedded in the top border line.
func (a *App) renderPanel(title string, active bool, outerW, outerH int, content string) string {
	b := lipgloss.RoundedBorder()
	innerW := outerW - 2
	innerH := outerH - 2
	if innerW < 1 {
		innerW = 1
	}
	if innerH < 1 {
		innerH = 1
	}

	var borderSty, titleSty lipgloss.Style
	if active {
		borderSty = a.theme.BorderStrokeActive
		titleSty = a.theme.PanelTitleActive
	} else {
		borderSty = a.theme.BorderStrokeInactive
		titleSty = a.theme.PanelTitleInactive
	}

	var topLine string
	if title == "" {
		topLine = borderSty.Render(b.TopLeft + strings.Repeat(b.Top, innerW) + b.TopRight)
	} else {
		titleText := titleSty.Render(" " + title + " ")
		titleW := lipgloss.Width(titleText)
		dashTotal := innerW - titleW
		if dashTotal < 0 {
			dashTotal = 0
		}
		leftDash := 1
		rightDash := dashTotal - leftDash
		if rightDash < 0 {
			rightDash = 0
			leftDash = dashTotal
		}
		topLine = borderSty.Render(b.TopLeft+strings.Repeat(b.Top, leftDash)) +
			titleText +
			borderSty.Render(strings.Repeat(b.Top, rightDash)+b.TopRight)
	}

	bottomLine := borderSty.Render(b.BottomLeft + strings.Repeat(b.Bottom, innerW) + b.BottomRight)

	left := borderSty.Render(b.Left)
	right := borderSty.Render(b.Right)

	lines := strings.Split(strings.TrimRight(content, "\n"), "\n")
	for len(lines) < innerH {
		lines = append(lines, "")
	}
	lines = lines[:innerH]

	body := make([]string, innerH)
	for i, ln := range lines {
		pad := innerW - lipgloss.Width(ln)
		if pad > 0 {
			ln += strings.Repeat(" ", pad)
		}
		body[i] = left + ln + right
	}

	parts := make([]string, 0, 2+innerH)
	parts = append(parts, topLine)
	parts = append(parts, body...)
	parts = append(parts, bottomLine)
	return strings.Join(parts, "\n")
}

// renderStatusBar draws the one key-hint bar. Every screen goes through it, so
// the hints cannot disagree with each other or overflow silently.
func (a *App) renderStatusBar() string {
	return a.renderFooter(a.footerScope(), a.footerLeft())
}

// footerScope names the hints for what currently has focus.
func (a *App) footerScope() keys.Scope {
	switch a.screen {
	case screenTableInfo:
		return keys.ScopeTableInfo
	case screenServerInfo:
		return keys.ScopeServerInfo
	case screenQueryLog:
		return keys.ScopeQueryLog
	case screenCellViewer:
		return keys.ScopeCellViewer
	case screenGoto:
		return keys.ScopeGoto
	case screenDatabasePicker:
		return keys.ScopeGoto
	case screenSQLEditor:
		return keys.ScopeSQLEditor
	case screenDatasourcePicker:
		return keys.ScopeDatasourcePicker
	case screenPassword:
		return keys.ScopePassword
	case screenVariables:
		return keys.ScopePassword
	case screenHelp:
		return keys.ScopeHelp
	case screenError:
		return keys.ScopeError
	}
	if a.rowBrowserReady && a.focus == focusRowBrowser &&
		(a.rowBrowser.BlocksGlobalKeys() || a.rowBrowser.ExportMenuActive()) {
		return keys.ScopeModal
	}
	switch a.focus {
	case focusRowBrowser:
		return keys.ScopeRowBrowser
	case focusSQL:
		return keys.ScopeSQL
	}
	return keys.ScopeTables
}

// footerLeft is the transient half of the bar: activity, then the focused view's
// own status. It is truncated rather than allowed to push the hints off screen.
func (a *App) footerLeft() string {
	var parts []string
	if a.queryLog != nil && a.queryLog.RunningCount() > 0 {
		parts = append(parts, fmt.Sprintf("%s %d running: %s",
			a.appSpinner.View(), a.queryLog.RunningCount(), a.queryLog.CurrentLabel()))
	}
	if a.cacheLoading {
		parts = append(parts, a.appSpinner.View()+" schema loading")
	}
	if a.statusMsg != "" {
		parts = append(parts, a.statusMsg)
	}
	if a.screen == screenSplit && a.focus == focusRowBrowser && a.rowBrowserReady &&
		!a.rowBrowser.IsLoading() && a.rowBrowser.Err() == nil {
		if line := a.rowBrowser.StatusLine(); line != "" {
			parts = append(parts, line)
		}
	}
	if a.screen == screenSplit && a.focus == focusTables {
		if line := a.tableList.StatusLine(); line != "" {
			parts = append(parts, line)
		}
	}
	return strings.Join(parts, "  ")
}

// footerPrimaryMax caps the contextual hints. Beyond this the reference behind
// "?" is the better place to look.
const footerPrimaryMax = 3

func (a *App) renderFooter(scope keys.Scope, left string) string {
	bindings := a.keys.Footer(scope)
	if a.maximized && (scope == keys.ScopeTables || scope == keys.ScopeRowBrowser) {
		restore := key.NewBinding(key.WithKeys("z"), key.WithHelp("z", "restore"))
		bindings = append([]key.Binding{restore}, bindings...)
	}

	quit := renderHelpKey(a.theme, a.keys.Quit)
	tail := quit
	if len(bindings) > 0 && scope != keys.ScopeHelp {
		// The reference itself has nothing further to open.
		tail = a.theme.StatusKey.Render("?") + a.theme.StatusDesc.Render(" all") + "  " + quit
	}

	budget := a.width - 2
	leftW := lipgloss.Width(left)
	if half := budget / 2; leftW > half {
		leftW = half
	}
	var kept []string
	for i, b := range bindings {
		if i >= footerPrimaryMax {
			break
		}
		candidate := strings.Join(append(kept, renderHelpKey(a.theme, b)), "  ") + "  " + tail
		// Leave room for the 1-cell gap; left is truncated later to fit.
		if lipgloss.Width(candidate)+1 > budget {
			break
		}
		if i > 0 && lipgloss.Width(candidate)+leftW+1 > budget {
			break
		}
		kept = append(kept, renderHelpKey(a.theme, b))
	}
	right := strings.Join(append(kept, tail), "  ")

	rightW := lipgloss.Width(right)
	if maxRight := max(0, budget-1); rightW > maxRight {
		right = truncateCells(right, maxRight)
		rightW = lipgloss.Width(right)
	}
	leftBudget := budget - rightW - 1
	if leftBudget < 0 {
		leftBudget = 0
	}
	left = truncateCells(left, leftBudget)

	gap := budget - lipgloss.Width(left) - rightW
	if gap < 1 {
		gap = 1
	}
	content := a.theme.StatusDesc.Render(left) + strings.Repeat(" ", gap) + right
	return a.theme.StatusBar.Width(a.width).Render(content)
}

func renderHelpKey(t *style.Theme, b key.Binding) string {
	h := b.Help()
	return t.StatusKey.Render(h.Key) + t.StatusDesc.Render(" "+h.Desc)
}

// truncateCells cuts s to w terminal cells and marks the cut, so a long status
// string never hides the key hints.
func truncateCells(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	runes := []rune(s)
	for len(runes) > 0 && lipgloss.Width(string(runes)+"…") > w {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// textInputActive reports whether a key press belongs to a text field rather
// than to the app.
func (a *App) textInputActive() bool {
	switch a.screen {
	case screenGoto, screenSQLEditor, screenPassword, screenVariables, screenDatabasePicker:
		return true
	}
	if a.screen == screenServerInfo && a.serverInfoModel.FilterInputActive() {
		return true
	}
	if a.screen != screenSplit {
		return false
	}
	if a.focus == focusTables && a.tableList.BlocksGlobalKeys() {
		return true
	}
	return a.rowBrowserReady && a.rowBrowser.BlocksGlobalKeys()
}

// helpReachable reports whether "?" opens the reference from this screen. A
// screen with a focused text input keeps the key for typing.
func helpReachable(s screen) bool {
	switch s {
	case screenGoto, screenSQLEditor, screenPassword, screenVariables, screenDatabasePicker:
		return false
	}
	return true
}

// parseConnLabel extracts a safe display string (host/db only, no credentials).
func parseConnLabel(cs string) string {
	if cs == "" {
		return "no connection"
	}
	redacted := db.RedactDSN(cs)
	if u, err := url.Parse(redacted); err == nil && u.Host != "" {
		return u.Host + u.Path
	}
	return redacted
}
