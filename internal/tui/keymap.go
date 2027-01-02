package tui

import (
	"slices"
	"strings"

	"github.com/brettinternet/acred/internal/vault"
)

// place is where the keys go: a screen, or a state of one that has keys of its
// own. Each is one bit, so that an action can name all it works in.
type place uint32

const (
	onList place = 1 << iota
	onAccount
	onPrevious // the line of an account that opens the previous passwords
	onActivity
	onStatus
	onPanel  // the options or the tabs of a fill
	onFilter // typing the filter of the accounts or of the activity
	onForm
	onFormAdd  // "+ site" or "+ field"
	onFormFrom // a value that another manager is to give
	onPicker
	onFilePrompt // the path or the passphrase of a file
	onFileList
	onFileDetail
	onFileFilter
	onBackup // the path or the passphrase of a backup
	onMade   // a made passphrase
	onBusy   // what can only be cancelled
	onActions
	onQuestion

	inAccount = onAccount | onPrevious
	inForm    = onForm | onFormAdd | onFormFrom
	inFile    = onFileList | onFileDetail
	onScreens = onList | inAccount | onActivity | onStatus
	onRows    = onScreens | onPanel | inFile
	onTyping  = onFilter | inForm | onPicker | onFilePrompt | onFileFilter | onBackup | onActions
	anywhere  = ^place(0)
)

// placeNames say where an action works, in the list of actions.
var placeNames = []struct {
	on   place
	name string
}{
	{onList, "accounts"}, {inAccount, "account"}, {onActivity, "activity"}, {onPanel, "fill"},
	{inForm | onPicker, "form"}, {inFile | onFilePrompt, "import"}, {onBackup | onMade, "backup"},
}

// action is one thing a person can do. Dispatch, the list of actions, and the
// keys that are drawn all read it, so a key is written only here.
type action struct {
	name  string // in the list of actions, which leaves out one without a name
	words string // that it is found by as well
	// keys are names of Bubble Tea, or sequences of them with spaces between. The
	// first is the one that is drawn. Where text is typed, a key that the text
	// takes is not one of them.
	keys []string
	on   place
	item bool // it acts on what is selected
	// opens is that the list of actions runs it from the accounts as well, in the
	// account, which it opens.
	opens bool
	as    actionID // whose key does this on the right value
}

type actionID int

// The actions, in the order they are listed. The first of each screen sends no
// password, since enter runs it.
const (
	doNothing actionID = iota
	doOpen
	doCopy
	doCopyUsername
	doCopyPassword
	doCopyCode
	doShow
	doShowPassword
	doShowCode
	doPrevious
	doUseAgain
	doSignIn
	doFillOptions
	doEdit
	doRemove
	doTake
	doDetail
	doFix

	doCopyMade
	doWritten
	doWrite
	doAgents
	doAdd
	doImport
	doBackup
	doFilter
	doAccounts
	doActivity
	doStatus
	doNextScreen
	doPreviousScreen
	doRead
	doBack
	doQuit
	doQuitNow

	doDown
	doUp
	doHalfDown
	doHalfUp
	doPageDown
	doPageUp
	doFirst
	doLast
	doPreviousPart
	doNextPart
	doNextAccount
	doPreviousAccount
	doLeave

	doFill
	doToggle
	doNextTab
	doPreviousTab

	doSave
	doEnterField
	doAddLine
	doChoose
	doNextField
	doPreviousField
	doChange
	doShowTyped
	doRestore
	doRemoveLine

	doReadFile
	doBackupNext

	doActions
	doRunAction
	doKeepFilter
	doYes
	doNo
)

var catalog = [...]action{
	doOpen:         {name: "Open", words: "view detail", keys: []string{"enter", "l", "right", "tab", "shift+tab"}, on: onList, item: true},
	doCopy:         {name: "Copy value", words: "yank", keys: []string{"enter", "y"}, on: onAccount, item: true},
	doCopyUsername: {name: "Copy username", words: "user email", keys: []string{"u"}, on: onList | inAccount, item: true},
	doCopyPassword: {name: "Copy password", keys: []string{"p"}, on: onList | inAccount, item: true},
	doCopyCode:     {name: "Copy TOTP code", words: "2fa otp mfa", keys: []string{"t"}, on: onList | inAccount, item: true},
	// Not found by "hide": the list hides what is shown, so it only ever shows.
	doShow:         {name: "Show value", words: "reveal", keys: []string{"v"}, on: onAccount, item: true},
	doShowPassword: {name: "Show password", words: "reveal", as: doShow, on: inAccount, item: true, opens: true},
	doShowCode:     {name: "Show TOTP code", words: "2fa otp mfa reveal", as: doShow, on: inAccount, item: true, opens: true},
	doPrevious:     {name: "Previous passwords", words: "old history", keys: []string{"enter", "y", "v"}, on: onPrevious, item: true},
	doUseAgain:     {name: "Use previous password", words: "old restore", keys: []string{"U"}, on: onAccount, item: true},
	doSignIn:       {name: "Sign in", words: "login log fill submit", keys: []string{"f"}, on: onList | inAccount, item: true},
	doFillOptions:  {name: "Fill with options", words: "fields tab", keys: []string{"F"}, on: onList | inAccount, item: true},
	doEdit:         {name: "Edit", words: "change rename", keys: []string{"e"}, on: onList | inAccount, item: true},
	doRemove:       {name: "Remove", words: "delete", keys: []string{"d"}, on: onList | inAccount, item: true},
	doTake:         {name: "Take or leave", words: "choose mark", keys: []string{"space"}, on: inFile, item: true},
	doDetail:       {name: "Show detail", words: "view open", keys: []string{"enter"}, on: inFile, item: true},
	doFix:          {name: "Open what fixes it", words: "refusal account", keys: []string{"enter"}, on: onActivity, item: true},

	doCopyMade:       {name: "Copy passphrase", keys: []string{"c"}, on: onMade},
	doWritten:        {name: "Written down", words: "passphrase write", keys: []string{"y"}, on: onMade},
	doWrite:          {name: "Write accounts", words: "save import restore", keys: []string{"ctrl+s"}, on: inFile},
	doAgents:         {name: "Change agents", words: "allow confirm deny", keys: []string{"ctrl+t"}, on: inFile},
	doAdd:            {name: "Add account", words: "new create", keys: []string{"a"}, on: onList},
	doImport:         {name: "Import or restore", words: "file csv", keys: []string{"i"}, on: onList},
	doBackup:         {name: "Back up", words: "backup file", keys: []string{"b"}, on: onList},
	doFilter:         {name: "Filter", words: "search find", keys: []string{"/"}, on: onList | inAccount | onActivity | onFileList},
	doAccounts:       {name: "Accounts", words: "list tab", keys: []string{"1"}, on: onScreens},
	doActivity:       {name: "Activity", words: "log history tab", keys: []string{"2"}, on: onScreens},
	doStatus:         {name: "Status", words: "doctor checks tab", keys: []string{"3"}, on: onScreens},
	doNextScreen:     {name: "Next screen", words: "tab", keys: []string{"g t"}, on: onScreens},
	doPreviousScreen: {name: "Previous screen", words: "tab", keys: []string{"g T"}, on: onScreens},
	doRead:           {name: "Read again", words: "refresh reload", keys: []string{"R"}, on: onScreens},
	doBack:           {name: "Back", words: "cancel clear close discard", keys: []string{"esc", "ctrl+g"}, on: anywhere},
	doQuit:           {name: "Quit", words: "exit", keys: []string{"q"}, on: onRows},
	doQuitNow:        {name: "Quit from anywhere", words: "exit", keys: []string{"ctrl+c"}, on: anywhere},

	doDown:     {name: "Down", words: "move next", keys: []string{"j", "down", "ctrl+n"}, on: onRows | onFilter | inForm | onPicker | onFileFilter | onActions},
	doUp:       {name: "Up", words: "move previous", keys: []string{"k", "up", "ctrl+p"}, on: onRows | onFilter | inForm | onPicker | onFileFilter | onActions},
	doHalfDown: {name: "Half page down", words: "move", keys: []string{"ctrl+d"}, on: onRows},
	doHalfUp:   {name: "Half page up", words: "move", keys: []string{"ctrl+u"}, on: onRows},
	doPageDown: {name: "Page down", words: "move", keys: []string{"ctrl+f", "pgdown"}, on: onRows | onPicker | onActions},
	doPageUp:   {name: "Page up", words: "move", keys: []string{"ctrl+b", "pgup"}, on: onRows | onPicker | onActions},
	doFirst:    {name: "First", words: "move top", keys: []string{"g g", "home"}, on: onRows},
	doLast:     {name: "Last", words: "move bottom end", keys: []string{"G", "end"}, on: onRows},

	doPreviousPart: {name: "Previous part", words: "move group open", keys: []string{"["}, on: onList},
	doNextPart:     {name: "Next part", words: "move group other", keys: []string{"]"}, on: onList},

	doNextAccount:     {name: "Next account", words: "move open", keys: []string{"J"}, on: inAccount},
	doPreviousAccount: {name: "Previous account", words: "move open", keys: []string{"K"}, on: inAccount},
	doLeave:           {name: "Leave account", words: "back list", keys: []string{"h", "left", "backspace", "tab", "shift+tab"}, on: inAccount},

	doFill:        {name: "Fill", keys: []string{"enter"}, on: onPanel},
	doToggle:      {name: "Change option", words: "toggle choose", keys: []string{"space"}, on: onPanel},
	doNextTab:     {name: "Next tab", keys: []string{"l", "right"}, on: onPanel},
	doPreviousTab: {name: "Previous tab", keys: []string{"h", "left"}, on: onPanel},

	doSave:          {name: "Save", words: "write", keys: []string{"ctrl+s"}, on: inForm},
	doEnterField:    {keys: []string{"enter"}, on: onForm},
	doAddLine:       {name: "Add site or field", words: "new", keys: []string{"enter", "space"}, on: onFormAdd},
	doChoose:        {name: "Choose login", words: "1password bitwarden", keys: []string{"enter"}, on: onFormFrom | onPicker},
	doNextField:     {name: "Next field", words: "move enter", keys: []string{"tab"}, on: inForm},
	doPreviousField: {name: "Previous field", words: "move", keys: []string{"shift+tab"}, on: inForm},
	doChange:        {name: "Change source or choice", words: "generate command agents website http", keys: []string{"ctrl+t", "space"}, on: onForm | onFormFrom},
	doShowTyped:     {name: "Show or hide typed", words: "reveal", keys: []string{"ctrl+o"}, on: inForm},
	doRestore:       {name: "Put back saved", words: "restore undo", keys: []string{"ctrl+r"}, on: inForm},
	doRemoveLine:    {name: "Remove site or field", words: "delete", keys: []string{"ctrl+x"}, on: inForm},

	doReadFile:   {name: "Read file", words: "path passphrase next", keys: []string{"enter"}, on: onFilePrompt},
	doBackupNext: {name: "Next", words: "path passphrase", keys: []string{"enter"}, on: onBackup},

	doActions:    {keys: []string{"?", ":"}, on: onScreens | inFile | onMade},
	doRunAction:  {keys: []string{"enter"}, on: onActions},
	doKeepFilter: {keys: []string{"enter"}, on: onFilter | onFileFilter},
	doYes:        {keys: []string{"y"}, on: onQuestion},
	doNo:         {keys: []string{"n"}, on: onQuestion},
}

// bindings are the keys that do what a does.
func (a action) bindings() []string {
	if a.as != doNothing {
		return catalog[a.as].keys
	}
	return a.keys
}

// where says where a works.
func (a action) where() string {
	for _, p := range placeNames {
		if a.on&p.on != 0 {
			return p.name
		}
	}
	return ""
}

// copies is the value that an action copies.
var copies = map[actionID]string{
	doCopyUsername: vault.FieldUsername, doCopyPassword: vault.FieldPassword, doCopyCode: vault.FieldTOTP,
}

// keyOf is the key of an action as it is drawn.
func keyOf(id actionID) string { return catalog[id].bindings()[0] }

// actionOn is the action of a key or a sequence in a place, and whether more
// keys can follow it there.
func actionOn(at place, sequence string) (id actionID, more bool) {
	for id, a := range catalog {
		if a.on&at == 0 {
			continue
		}
		if slices.Contains(a.keys, sequence) {
			return actionID(id), false
		}
		more = more || slices.ContainsFunc(a.keys, func(key string) bool {
			return strings.HasPrefix(key, sequence+" ")
		})
	}
	return doNothing, more
}

// press is the action of a key, after the keys of a sequence that came before.
func (m *model) press(at place, key string) actionID {
	prefix := m.prefix
	m.prefix = ""
	if m.types(at, key) {
		return doNothing
	}
	id, more := actionOn(at, key)
	switch {
	case prefix != "" && id != doQuitNow:
		// A key that does not go on with it is dropped with it, as in bl.
		id, _ = actionOn(at, prefix+" "+key)
	case more:
		m.prefix = key
	}
	return id
}

// types reports that the key is typed, or moves in what is typed.
func (m *model) types(at place, key string) bool {
	if at&onTyping == 0 {
		return false
	}
	// These lines of a form hold no text, and space does what they do.
	if key == "space" && at&inForm != 0 {
		if kind := m.form.focus.kind; kind == rowAddSite || kind == rowAddField || kind == rowAllowHTTP {
			return false
		}
	}
	var line lineInput
	taken, _ := line.edit(key, "")
	return taken
}

// place is where the next key goes.
func (m *model) place() place {
	switch {
	case m.ask != nil:
		return onQuestion
	case m.actions != nil:
		return onActions
	}
	return m.placeBelow()
}

// placeBelow is the place without a question or the list of actions.
func (m *model) placeBelow() place {
	switch {
	case m.screen == formScreen:
		return m.form.place()
	case m.screen == fileScreen:
		return m.fileView.place()
	case m.screen == backupScreen:
		return m.backup.place()
	case m.panel != nil:
		return onPanel
	case m.filtering:
		return onFilter
	case m.screen == accountScreen:
		if v, ok := m.account.selected(); ok && v.Name == "" {
			return onPrevious
		}
		return onAccount
	case m.screen == activityScreen:
		return onActivity
	case m.screen == statusScreen:
		return onStatus
	}
	return onList
}

func (f *form) place() place {
	switch {
	case f.picker != nil && !f.picker.waiting():
		return onPicker
	case f.picker != nil || f.loading || f.saving:
		return onBusy
	case f.focus.from != "":
		return onFormFrom
	case f.focus.kind == rowAddSite || f.focus.kind == rowAddField:
		return onFormAdd
	}
	return onForm
}

func (f *fileView) place() place {
	switch {
	case f.phase == filePath || f.phase == filePassphrase:
		return onFilePrompt
	case f.phase != fileList:
		return onBusy
	case f.filtering:
		return onFileFilter
	case f.detail:
		return onFileDetail
	}
	return onFileList
}

func (b *backupView) place() place {
	switch b.phase {
	case backupApproving, backupWriting:
		return onBusy
	case backupMade:
		return onMade
	}
	return onBackup
}

// moves is how far an action moves a cursor or a page.
func moves(id actionID, page int) (int, bool) {
	page = max(1, page)
	switch id {
	case doDown:
		return 1, true
	case doUp:
		return -1, true
	case doHalfDown:
		return max(1, page/2), true
	case doHalfUp:
		return -max(1, page/2), true
	case doPageDown:
		return page, true
	case doPageUp:
		return -page, true
	case doFirst:
		return -1 << 30, true
	case doLast:
		return 1 << 30, true
	}
	return 0, false
}
