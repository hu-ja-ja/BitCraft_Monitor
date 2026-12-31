package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"
	"github.com/hu-ja-ja/BitCraft_Monitor/locales"
)

const (
	bitcraftSteamAppID      = "3454650"
	steamLaunchFlag         = "--launch-game"
	steamLaunchMarker       = " --launch-game %command%"
	steamLaunchRemoveFlag   = "--remove-steam-launch"
	steamLaunchBackupSuffix = ".bitcraft-monitor.bak"
)

var (
	errSteamRunning       = errors.New("Steam is running")
	errBitcraftRunning    = errors.New("BitCraft is running")
	errSteamNotFound      = errors.New("Steam was not found")
	errSteamCustomOptions = errors.New("launch options contain %command%")
	errSteamDevBuild      = errors.New("auto-launch cannot be enabled from a development build")
)

// steamLaunchMode reports whether Steam started this process as BitCraft's
// launch command, and returns the game command that follows the flag.
func steamLaunchMode(args []string) ([]string, bool) {
	if len(args) == 0 || args[0] != steamLaunchFlag {
		return nil, false
	}
	return args[1:], true
}

// steamProcessStarter starts a process and returns the function that waits
// for it to exit.
type steamProcessStarter func(exe string, args []string, dir string) (wait func() error, err error)

func startSteamProcess(exe string, args []string, dir string) (func() error, error) {
	cmd := exec.Command(exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd.Wait, nil
}

// runSteamGame starts BitCraft as a child, then starts the normal Monitor
// instance outside Steam's process tree. Staying alive until BitCraft exits
// keeps Steam's playtime and running state tied to the game without a console
// window, while the UI can outlive the game without Steam tracking it.
func runSteamGame(args []string, log *slog.Logger) error {
	return runSteamGameWith(args, os.Executable, startSteamProcess, startSteamUIProcess, func(err error) {
		if log != nil {
			log.Warn("monitor launch failed", "err", err)
		}
		showSteamLaunchError(err, false)
	})
}

func runSteamGameWith(args []string, monitorExe func() (string, error), start, startUI steamProcessStarter, monitorFailed func(error)) error {
	if len(args) == 0 {
		return errors.New("missing game command")
	}
	waitGame, err := start(args[0], args[1:], filepath.Dir(args[0]))
	if err != nil {
		return err
	}
	exe, err := monitorExe()
	if err != nil {
		if monitorFailed != nil {
			monitorFailed(err)
		}
	} else if waitUI, err := startUI(exe, nil, ""); err != nil {
		if monitorFailed != nil {
			monitorFailed(err)
		}
	} else {
		go func() { _ = waitUI() }()
	}
	_ = waitGame()
	return nil
}

// showSteamLaunchError shows a native message box from the windowless launch
// process. gameFailed is false when BitCraft started but the Monitor UI did not.
func showSteamLaunchError(err error, gameFailed bool) {
	msg := locales.In(steamLaunchLocale())
	logPath := filepath.Join(appDataDir(), "logs", "monitor.log")
	body := msg.SteamLaunchMonitorFailed(err.Error(), logPath)
	if gameFailed {
		body = msg.SteamLaunchGameFailed(err.Error(), logPath)
	}
	steamMessageBox(msg.SteamLaunchErrorTitle(), body)
}

func steamLaunchLocale() string {
	if data, err := os.ReadFile(filepath.Join(appDataDir(), "config.json")); err == nil {
		var cfg struct {
			Locale string `json:"locale"`
		}
		if json.Unmarshal(data, &cfg) == nil && cfg.Locale != "" {
			return cfg.Locale
		}
	}
	return systemUILocale()
}

// bitcraftLaunchOptions returns BitCraft's new Steam launch options. The hook
// points at Monitor, which launches BitCraft, so Steam tracks a windowless
// process until the game exits. Existing plain flags are kept.
func bitcraftLaunchOptions(current, exe string, enable bool) (string, error) {
	trimmed := strings.TrimSpace(current)
	before, after, ours := steamHookOptions(trimmed, exe)
	if !ours {
		before, after = "", trimmed
	}
	hasCommand := strings.Contains(strings.ToLower(trimmed), "%command%")
	if !enable {
		if !ours {
			return current, nil
		}
		return joinSteamOptions(before, after), nil
	}
	if hasCommand && !ours {
		return "", errSteamCustomOptions
	}
	if exe == "" || strings.ContainsAny(exe, "\"\r\n") || strings.Contains(exe, "%command%") {
		return "", fmt.Errorf("invalid monitor path %q", exe)
	}
	hook := `"` + exe + `"` + steamLaunchMarker
	if after != "" {
		hook += " " + after
	}
	if before != "" {
		hook = before + " " + hook
	}
	return hook, nil
}

// steamHookOptions reports whether current holds Monitor's hook and splits
// the options before and after it. The hook's executable must have Monitor's
// name so that other %command% wrappers are left alone.
func steamHookOptions(current, exe string) (before, after string, ok bool) {
	trimmed := strings.TrimSpace(current)
	cmdIdx := strings.Index(trimmed, "%command%")
	const marker = " --launch-game "
	if cmdIdx < 0 || exe == "" || !strings.HasSuffix(trimmed[:cmdIdx], marker) {
		return "", "", false
	}
	head := strings.TrimSuffix(trimmed[:cmdIdx], marker)
	if !strings.HasSuffix(head, `"`) {
		return "", "", false
	}
	open := strings.LastIndexByte(head[:len(head)-1], '"')
	if open < 0 || !strings.EqualFold(steamPathBase(head[open+1:len(head)-1]), steamPathBase(exe)) {
		return "", "", false
	}
	return strings.TrimSpace(head[:open]), strings.TrimSpace(trimmed[cmdIdx+len("%command%"):]), true
}

func steamPathBase(p string) string {
	return path.Base(strings.ReplaceAll(p, `\`, "/"))
}

func joinSteamOptions(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " ")
}

type steamLaunchChange struct {
	path     string
	newText  string
	mode     os.FileMode
	original []byte
}

func planSteamLaunchOptions(root, appID, exe string, enable bool, blocked func() error) ([]steamLaunchChange, error) {
	files, err := steamLocalConfigFiles(root)
	if err != nil {
		return nil, err
	}
	var changes []steamLaunchChange
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		text := string(data)
		current, exists, err := vdfGetLaunchOptions(text, appID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if !exists {
			current = ""
		}
		next, err := bitcraftLaunchOptions(current, exe, enable)
		if err != nil {
			return nil, err
		}
		if !enable && (!exists || next == current) {
			continue
		}
		if enable && exists && next == current {
			continue
		}
		var newText string
		if next == "" {
			newText, err = vdfRemoveLaunchOptions(text, appID)
		} else {
			newText, err = vdfSetLaunchOptions(text, appID, next)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		changes = append(changes, steamLaunchChange{path: path, newText: newText, mode: info.Mode(), original: data})
	}
	// Nothing to change is a no-op, so uninstalling works while Steam runs
	// when the hook was never enabled.
	if len(changes) > 0 && blocked != nil {
		if err := blocked(); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

func updateSteamLaunchOptions(root, appID, exe string, enable bool, blocked func() error) (bool, error) {
	changes, err := planSteamLaunchOptions(root, appID, exe, enable, blocked)
	if err != nil {
		return false, err
	}
	if len(changes) == 0 {
		return false, nil
	}
	var written []steamLaunchChange
	restore := func() {
		for i := len(written) - 1; i >= 0; i-- {
			ch := written[i]
			tmp := ch.path + ".bitcraft-monitor.tmp"
			if err := os.WriteFile(tmp, ch.original, ch.mode); err == nil {
				if err := os.Rename(tmp, ch.path); err != nil {
					_ = os.Remove(tmp)
				}
			}
		}
	}
	for _, ch := range changes {
		if blocked != nil {
			if err := blocked(); err != nil {
				restore()
				return false, err
			}
		}
		backup := ch.path + steamLaunchBackupSuffix
		if _, err := os.Stat(backup); os.IsNotExist(err) {
			if err := os.WriteFile(backup, ch.original, ch.mode); err != nil {
				restore()
				return false, err
			}
		}
		tmp := ch.path + ".bitcraft-monitor.tmp"
		if err := os.WriteFile(tmp, []byte(ch.newText), ch.mode); err != nil {
			restore()
			return false, err
		}
		if err := os.Rename(tmp, ch.path); err != nil {
			_ = os.Remove(tmp)
			restore()
			return false, err
		}
		written = append(written, ch)
	}
	return len(written) > 0, nil
}

func steamLocalConfigFiles(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, "userdata"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, errSteamNotFound
		}
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() || !steamUserID(entry.Name()) {
			continue
		}
		path := filepath.Join(root, "userdata", entry.Name(), "config", "localconfig.vdf")
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			files = append(files, path)
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, errSteamNotFound
	}
	return files, nil
}

func steamUserID(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < '0' || name[i] > '9' {
			return false
		}
	}
	return true
}

func steamLaunchTarget() (root, exe string, err error) {
	root, err = steamInstallRoot()
	if err != nil {
		return "", "", err
	}
	exe, err = os.Executable()
	if err != nil {
		return "", "", err
	}
	exe, err = filepath.Abs(exe)
	if err != nil {
		return "", "", err
	}
	return root, exe, nil
}

func setSteamBitcraftLaunchHook(enable bool) (bool, error) {
	if enable && mygo.IsDev() {
		return false, errSteamDevBuild
	}
	root, exe, err := steamLaunchTarget()
	if err != nil {
		return false, err
	}
	return updateSteamLaunchOptions(root, bitcraftSteamAppID, exe, enable, steamLaunchBlocked)
}

func checkSteamBitcraftLaunchHook(enable bool) (bool, error) {
	if enable && mygo.IsDev() {
		return false, errSteamDevBuild
	}
	root, exe, err := steamLaunchTarget()
	if err != nil {
		return false, err
	}
	changes, err := planSteamLaunchOptions(root, bitcraftSteamAppID, exe, enable, steamLaunchBlocked)
	if err != nil {
		return false, err
	}
	return len(changes) > 0, nil
}

func steamLaunchBlocked() error {
	if steamIsRunning() {
		return errSteamRunning
	}
	if bitcraftIsRunning() {
		return errBitcraftRunning
	}
	return nil
}

// steamHookState reports whether none, some, or all accounts' BitCraft
// launch options hold Monitor's hook.
func steamHookState() (string, error) {
	root, err := steamInstallRoot()
	if err != nil {
		return "", err
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	files, err := steamLocalConfigFiles(root)
	if err != nil {
		return "", err
	}
	anyHooked := false
	allHooked := true
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		current, exists, err := vdfGetLaunchOptions(string(data), bitcraftSteamAppID)
		if err != nil {
			return "", err
		}
		hooked := false
		if exists {
			_, _, hooked = steamHookOptions(current, exe)
		}
		if hooked {
			anyHooked = true
		} else {
			allHooked = false
		}
	}
	switch {
	case !anyHooked:
		return "off", nil
	case allHooked:
		return "on", nil
	default:
		return "partial", nil
	}
}

func (a *App) refreshSteamHookState() {
	state, err := steamHookState()
	if err != nil {
		state = ""
	}
	a.steamHookState.Set(state)
}

func steamHookStateText(state string) string {
	switch state {
	case "on":
		return locales.SteamHookStateOn()
	case "off":
		return locales.SteamHookStateOff()
	case "partial":
		return locales.SteamHookStatePartial()
	default:
		return locales.SteamHookStateUnknown()
	}
}

func steamHookErrorMessage(err error) string {
	switch {
	case errors.Is(err, errSteamRunning), errors.Is(err, errBitcraftRunning):
		return locales.SteamHookSteamRunning()
	case errors.Is(err, errSteamNotFound):
		return locales.SteamHookNotFound()
	case errors.Is(err, errSteamCustomOptions):
		return locales.SteamHookCustomOptions()
	case errors.Is(err, errSteamDevBuild):
		return locales.SteamHookDevBuild()
	default:
		return locales.SteamHookFailed(err.Error())
	}
}

func (a *App) setSteamAutoLaunch(enable bool) {
	msg := a.steamHookMsg
	msg.Set("")
	showError := func(err error) {
		steamMessageBox(locales.SteamHookErrorTitle(), steamHookErrorMessage(err))
	}
	wouldChange, err := checkSteamBitcraftLaunchHook(enable)
	if err != nil {
		showError(err)
		a.refreshSteamHookState()
		return
	}
	if !wouldChange {
		if enable {
			msg.Set(locales.SteamHookAdded())
		} else {
			msg.Set(locales.SteamHookNotSet())
		}
		a.refreshSteamHookState()
		return
	}
	title, body := locales.SteamHookConfirmEnableTitle(), locales.SteamHookConfirmEnableMessage()
	if !enable {
		title, body = locales.SteamHookConfirmDisableTitle(), locales.SteamHookConfirmDisableMessage()
	}
	if !steamConfirmBox(title, body) {
		return
	}
	changed, err := setSteamBitcraftLaunchHook(enable)
	if err != nil {
		showError(err)
		a.refreshSteamHookState()
		return
	}
	switch {
	case !enable && !changed:
		msg.Set(locales.SteamHookNotSet())
	case enable:
		msg.Set(locales.SteamHookAdded())
	default:
		msg.Set(locales.SteamHookRemoved())
	}
	a.refreshSteamHookState()
}

// VDF (Valve KeyValues) support: only LaunchOptions is read or changed, and
// only its quoted value span is replaced in place, so every other byte of
// Steam's config stays as Steam wrote it.

type vdfTokenKind uint8

const (
	vdfString vdfTokenKind = iota
	vdfOpen
	vdfClose
)

type vdfToken struct {
	kind       vdfTokenKind
	start, end int
	value      string
}

type vdfNode struct {
	name       string
	keyStart   int
	value      string
	hasValue   bool
	valueStart int
	valueEnd   int
	openPos    int
	closePos   int
	children   []*vdfNode
}

func vdfLex(text string) ([]vdfToken, error) {
	var tokens []vdfToken
	i := 0
	if strings.HasPrefix(text, "\xef\xbb\xbf") {
		i = 3
	}
	for i < len(text) {
		c := text[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '/' && i+1 < len(text) && text[i+1] == '/' {
			for i < len(text) && text[i] != '\n' {
				i++
			}
			continue
		}
		if c == '{' {
			tokens = append(tokens, vdfToken{kind: vdfOpen, start: i, end: i + 1})
			i++
			continue
		}
		if c == '}' {
			tokens = append(tokens, vdfToken{kind: vdfClose, start: i, end: i + 1})
			i++
			continue
		}
		if c == '"' {
			start := i
			i++
			var b strings.Builder
			for i < len(text) && text[i] != '"' {
				if text[i] == '\\' && i+1 < len(text) {
					i++
					switch text[i] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					default:
						b.WriteByte(text[i])
					}
					i++
					continue
				}
				b.WriteByte(text[i])
				i++
			}
			if i >= len(text) {
				return nil, fmt.Errorf("VDF unterminated string at %d", start)
			}
			i++
			tokens = append(tokens, vdfToken{kind: vdfString, start: start, end: i, value: b.String()})
			continue
		}
		start := i
		for i < len(text) {
			c := text[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '{' || c == '}' || c == '"' {
				break
			}
			if c == '/' && i+1 < len(text) && text[i+1] == '/' {
				break
			}
			i++
		}
		if i == start {
			return nil, fmt.Errorf("VDF unexpected character %q at %d", text[i], i)
		}
		tokens = append(tokens, vdfToken{kind: vdfString, start: start, end: i, value: text[start:i]})
	}
	return tokens, nil
}

func vdfParse(text string) ([]*vdfNode, error) {
	tokens, err := vdfLex(text)
	if err != nil {
		return nil, err
	}
	pos := 0
	var parseBlock func(expectClose bool) ([]*vdfNode, int, error)
	parseBlock = func(expectClose bool) ([]*vdfNode, int, error) {
		var nodes []*vdfNode
		for pos < len(tokens) {
			tok := tokens[pos]
			if tok.kind == vdfClose {
				if !expectClose {
					return nil, 0, fmt.Errorf("VDF unexpected } at %d", tok.start)
				}
				pos++
				return nodes, tok.start, nil
			}
			if tok.kind != vdfString {
				return nil, 0, fmt.Errorf("VDF expected key at %d", tok.start)
			}
			key := tok
			pos++
			if pos >= len(tokens) {
				return nil, 0, fmt.Errorf("VDF missing value for %q", key.value)
			}
			val := tokens[pos]
			node := &vdfNode{name: key.value, keyStart: key.start, openPos: -1, closePos: -1}
			switch val.kind {
			case vdfOpen:
				node.openPos = val.start
				pos++
				children, closePos, err := parseBlock(true)
				if err != nil {
					return nil, 0, err
				}
				node.children = children
				node.closePos = closePos
			case vdfString:
				node.hasValue = true
				node.value = val.value
				node.valueStart, node.valueEnd = val.start, val.end
				pos++
			default:
				return nil, 0, fmt.Errorf("VDF unexpected } after %q", key.value)
			}
			nodes = append(nodes, node)
		}
		if expectClose {
			return nil, 0, errors.New("VDF missing }")
		}
		return nodes, 0, nil
	}
	nodes, _, err := parseBlock(false)
	if err != nil {
		return nil, err
	}
	return nodes, nil
}

func vdfChildBlock(nodes []*vdfNode, name string) *vdfNode {
	for _, node := range nodes {
		if !node.hasValue && strings.EqualFold(node.name, name) {
			return node
		}
	}
	return nil
}

func vdfChildValue(nodes []*vdfNode, name string) *vdfNode {
	for _, node := range nodes {
		if node.hasValue && strings.EqualFold(node.name, name) {
			return node
		}
	}
	return nil
}

func vdfSteamApps(root []*vdfNode) *vdfNode {
	path := []string{"UserLocalConfigStore", "Software", "Valve", "Steam", "apps"}
	var node *vdfNode
	children := root
	for _, name := range path {
		node = vdfChildBlock(children, name)
		if node == nil {
			return nil
		}
		children = node.children
	}
	return node
}

func vdfGetLaunchOptions(text, appID string) (string, bool, error) {
	root, err := vdfParse(text)
	if err != nil {
		return "", false, err
	}
	apps := vdfSteamApps(root)
	if apps == nil {
		return "", false, errors.New("Steam apps section not found")
	}
	app := vdfChildBlock(apps.children, appID)
	if app == nil {
		return "", false, nil
	}
	value := vdfChildValue(app.children, "LaunchOptions")
	if value == nil {
		return "", false, nil
	}
	return value.value, true, nil
}

func vdfSetLaunchOptions(text, appID, value string) (string, error) {
	if strings.ContainsAny(value, "\r\n\t") {
		return "", errors.New("launch options must be one line")
	}
	root, err := vdfParse(text)
	if err != nil {
		return "", err
	}
	apps := vdfSteamApps(root)
	if apps == nil {
		return "", errors.New("Steam apps section not found")
	}
	quoted := vdfQuote(value)
	app := vdfChildBlock(apps.children, appID)
	if app == nil {
		nl := vdfNewline(text)
		start := vdfLineStart(text, apps.closePos)
		closeIndent := vdfLineIndent(text, apps.closePos)
		appIndent := closeIndent + "\t"
		childIndent := appIndent + "\t"
		block := appIndent + `"` + appID + `"` + nl +
			appIndent + "{" + nl +
			childIndent + `"LaunchOptions"` + "\t\t" + quoted + nl +
			appIndent + "}" + nl
		return vdfVerifyLaunchOptions(text[:start]+block+text[start:], appID, value)
	}
	if valueNode := vdfChildValue(app.children, "LaunchOptions"); valueNode != nil {
		edited := text[:valueNode.valueStart] + quoted + text[valueNode.valueEnd:]
		return vdfVerifyLaunchOptions(edited, appID, value)
	}
	if vdfChildBlock(app.children, "LaunchOptions") != nil {
		return "", errors.New("LaunchOptions is not a value")
	}
	nl := vdfNewline(text)
	indent := vdfLineIndent(text, app.openPos) + "\t"
	pos := app.openPos + 1
	prefix := ""
	if strings.HasPrefix(text[pos:], "\r\n") {
		pos += 2
	} else if strings.HasPrefix(text[pos:], "\n") {
		pos++
	} else {
		prefix = nl
	}
	insert := prefix + indent + `"LaunchOptions"` + "\t\t" + quoted + nl
	return vdfVerifyLaunchOptions(text[:pos]+insert+text[pos:], appID, value)
}

func vdfVerifyLaunchOptions(text, appID, want string) (string, error) {
	got, ok, err := vdfGetLaunchOptions(text, appID)
	if err != nil {
		return "", err
	}
	if !ok || got != want {
		return "", errors.New("Steam config verification failed")
	}
	return text, nil
}

// vdfRemoveLaunchOptions removes BitCraft's LaunchOptions entry, and its app
// block too when that entry was the only thing in it.
func vdfRemoveLaunchOptions(text, appID string) (string, error) {
	root, err := vdfParse(text)
	if err != nil {
		return "", err
	}
	apps := vdfSteamApps(root)
	if apps == nil {
		return "", errors.New("Steam apps section not found")
	}
	app := vdfChildBlock(apps.children, appID)
	if app == nil {
		return text, nil
	}
	valueNode := vdfChildValue(app.children, "LaunchOptions")
	if valueNode == nil {
		return text, nil
	}
	if len(app.children) == 1 {
		start, ok := vdfLineBefore(text, app.keyStart)
		if !ok {
			return "", errors.New("Steam app block is not on its own line")
		}
		end, ok := vdfLineAfter(text, app.closePos+1)
		if !ok {
			return "", errors.New("Steam app block does not end its line")
		}
		edited := text[:start] + text[end:]
		got, exists, err := vdfGetLaunchOptions(edited, appID)
		if err != nil || exists || got != "" {
			return "", errors.New("Steam config verification failed")
		}
		return edited, nil
	}
	start, ok := vdfLineBefore(text, valueNode.keyStart)
	if !ok {
		return "", errors.New("LaunchOptions is not on its own line")
	}
	end, ok := vdfLineAfter(text, valueNode.valueEnd)
	if !ok {
		return "", errors.New("LaunchOptions does not end its line")
	}
	edited := text[:start] + text[end:]
	if _, exists, err := vdfGetLaunchOptions(edited, appID); err != nil || exists {
		return "", errors.New("Steam config verification failed")
	}
	return edited, nil
}

// vdfLineBefore returns the start of the line containing pos when only
// indentation precedes pos on that line.
func vdfLineBefore(text string, pos int) (int, bool) {
	start := vdfLineStart(text, pos)
	for i := start; i < pos; i++ {
		if text[i] != ' ' && text[i] != '\t' {
			return 0, false
		}
	}
	return start, true
}

// vdfLineAfter returns the offset after the line containing the byte at pos
// when only spaces and tabs follow pos up to the line ending.
func vdfLineAfter(text string, pos int) (int, bool) {
	i := pos
	for i < len(text) && (text[i] == ' ' || text[i] == '\t') {
		i++
	}
	if strings.HasPrefix(text[i:], "\r\n") {
		return i + 2, true
	}
	if strings.HasPrefix(text[i:], "\n") {
		return i + 1, true
	}
	return 0, false
}

func vdfQuote(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' || s[i] == '"' {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	b.WriteByte('"')
	return b.String()
}

func vdfNewline(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

func vdfLineStart(text string, pos int) int {
	if i := strings.LastIndexByte(text[:pos], '\n'); i >= 0 {
		return i + 1
	}
	return 0
}

func vdfLineIndent(text string, pos int) string {
	start := vdfLineStart(text, pos)
	end := start
	for end < len(text) && (text[end] == ' ' || text[end] == '\t') {
		end++
	}
	if end > pos {
		return ""
	}
	return text[start:end]
}
