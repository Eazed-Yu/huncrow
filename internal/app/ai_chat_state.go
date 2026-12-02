package app

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	mygomd "github.com/egoist/mygo/ui/markdown"

	"github.com/Licoy/huncrow/internal/acp"
	"github.com/Licoy/huncrow/internal/agents"
	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// aiChatStatus is the lifecycle state of the active AI conversation.
type aiChatStatus int

const (
	aiChatIdle aiChatStatus = iota
	aiChatConnecting
	aiChatReady
	aiChatRunning
	aiChatAuthRequired
	aiChatError
	aiChatDisconnected
)

// aiMarkdownEntryCache caches the last rendered entry revision and markdown
// options for a single transcript entry so streaming rebuilds only changed entries.
type aiMarkdownEntryCache struct {
	rev       uint64
	text      string
	streaming bool
	opts      *mygomd.Options
}

// aiChatSession holds the UI state for the single active conversation in a window.
type aiChatSession struct {
	agent            agents.Agent
	info             agents.ChatInfo
	transcript       *agents.Transcript
	status           aiChatStatus
	errMsg           string
	authErr          *agents.AuthRequiredError
	authBusy         bool
	authNotice       string
	authErrMsg       string
	sentCount        int
	firstPrompt      string
	planExpanded     bool
	expandedThoughts map[int]bool
	expandedTools    map[string]bool
	permResponding   map[agents.PermissionID]bool
	permFocused      map[agents.PermissionID]bool
	permHandles      map[agents.PermissionID]*ui.Handle
	scroll           ui.ScrollState
	autoScroll       bool
	wantScrollBottom bool
	lastScrollRev    uint64
	lastScrollY      float32
	lastScrollMaxY   float32
	mdCache          map[int]*aiMarkdownEntryCache
}

// updateAIAutoScroll updates autoScroll based on the committed scroll position
// and reports whether this frame should pin scroll.Y to the bottom. Only an
// explicit upward scroll (scrollY decreasing while above the bottom threshold)
// disables autoScroll; content growth increasing maxY never cancels it.
func (c *aiChatSession) updateAutoScroll(rev uint64, running bool) (pinBottom bool) {
	y, maxY := c.scroll.Y, c.scroll.MaxY
	validY := y < math.MaxFloat32/2
	nearBottom := maxY <= 0 || (validY && y >= maxY-theme.AIScrollBottomMargin)

	if validY {
		if c.autoScroll {
			if !c.wantScrollBottom && !nearBottom && y < c.lastScrollY-theme.Space1 {
				c.autoScroll = false
			}
		} else if nearBottom && maxY > 0 {
			c.autoScroll = true
		}
	}

	grew := maxY > c.lastScrollMaxY+theme.Space1
	revChanged := rev != c.lastScrollRev
	shouldPin := c.wantScrollBottom || (c.autoScroll && (revChanged || (grew && (running || !nearBottom))))

	if validY {
		c.lastScrollY = y
	}
	c.lastScrollMaxY = maxY
	c.lastScrollRev = rev
	if shouldPin {
		c.wantScrollBottom = false
		c.autoScroll = true
		return true
	}
	return false
}

func newAIChatSession(agent agents.Agent) *aiChatSession {
	return &aiChatSession{
		agent:            agent,
		transcript:       &agents.Transcript{},
		status:           aiChatConnecting,
		planExpanded:     true,
		expandedThoughts: make(map[int]bool),
		expandedTools:    make(map[string]bool),
		permResponding:   make(map[agents.PermissionID]bool),
		permFocused:      make(map[agents.PermissionID]bool),
		permHandles:      make(map[agents.PermissionID]*ui.Handle),
		autoScroll:       true,
		mdCache:          make(map[int]*aiMarkdownEntryCache),
	}
}

// aiChatState holds all AI chat state owned by a Workbench.
type aiChatState struct {
	service         *agents.Service
	chat            *aiChatSession
	gen             uint64
	selectedAgentID string

	// pending buffers updates and permissions that arrive before Open/Resume
	// delivers ChatInfo to the UI thread.
	pending map[agents.ChatID]*agents.Transcript

	// pendingSend queues a preset prompt from a context action while the panel
	// is opening or connecting.
	pendingSend *aiPendingPrompt

	draft          string
	refs           []agents.Ref
	inputHandle    ui.Handle
	inputBoxHandle ui.Handle
	focusInput     bool
	insertNewline  bool

	comp    aiCompletionState
	history aiHistoryState

	// chatIndex is lazily opened in the background; access guarded by chatIndexMu.
	chatIndexMu    sync.Mutex
	chatIndex      *agents.ChatIndex
	chatIndexTried bool

	// Cached AI markdown themes (normal and muted for thoughts).
	mdThemeDark   bool
	mdThemeFont   string
	mdThemeVer    uint64
	mdThemePal    theme.Palette
	mdThemeNormal *mygomd.Theme
	mdThemeMuted  *mygomd.Theme

	// hostMu guards hostDone and hostClosed for concurrent Host callbacks.
	hostMu     sync.Mutex
	hostDone   chan struct{}
	hostClosed bool

	// opCtx/opCancel bound in-flight Open/Resume/Prompt/SetOption/Authenticate calls.
	opCtx    context.Context
	opCancel context.CancelFunc
}

func (s *aiChatState) nextGen() uint64 {
	s.gen++
	return s.gen
}

func (s *aiChatState) ensureOpContext(parent context.Context) context.Context {
	if s.opCtx == nil {
		if parent == nil {
			parent = context.Background()
		}
		s.opCtx, s.opCancel = context.WithCancel(parent)
	}
	return s.opCtx
}

func (s *aiChatState) resetOpContext(parent context.Context) {
	if s.opCancel != nil {
		s.opCancel()
		s.opCtx, s.opCancel = nil, nil
	}
	if parent != nil && parent.Err() == nil {
		s.opCtx, s.opCancel = context.WithCancel(parent)
	}
}

// aiBufferEventUpdate applies an EventUpdate to the active chat if it matches,
// or buffers it by ChatID while a connection is pending.
func (s *aiChatState) bufferEventUpdate(chatID agents.ChatID, update acp.Update) (matchedActive bool, titleChanged bool) {
	if s.chat != nil && s.chat.info.ID != "" && s.chat.info.ID == chatID {
		prevTitle := s.chat.transcript.Title
		s.chat.transcript.Apply(update)
		return true, s.chat.transcript.Title != prevTitle
	}
	if s.chat != nil && s.chat.status == aiChatConnecting {
		if s.pending == nil {
			s.pending = make(map[agents.ChatID]*agents.Transcript)
		}
		tr := s.pending[chatID]
		if tr == nil {
			tr = &agents.Transcript{}
			s.pending[chatID] = tr
		}
		tr.Apply(update)
	}
	return false, false
}

// bufferEventPermission attaches a permission request to the active chat or
// buffers it into pending while connecting.
func (s *aiChatState) bufferEventPermission(ev agents.EventPermission) (matchedActive bool) {
	if s.chat != nil && s.chat.info.ID != "" && s.chat.info.ID == ev.Chat {
		s.chat.transcript.SetPermission(ev)
		return true
	}
	if s.chat != nil && s.chat.status == aiChatConnecting {
		if s.pending == nil {
			s.pending = make(map[agents.ChatID]*agents.Transcript)
		}
		tr := s.pending[ev.Chat]
		if tr == nil {
			tr = &agents.Transcript{}
			s.pending[ev.Chat] = tr
		}
		tr.SetPermission(ev)
	}
	return false
}

// clearEventPermission dismisses a resolved permission across the active chat
// and any pending transcripts.
func (s *aiChatState) clearEventPermission(id agents.PermissionID) {
	if s.chat != nil && s.chat.transcript != nil {
		s.chat.transcript.ClearPermission(id)
		delete(s.chat.permResponding, id)
		delete(s.chat.permFocused, id)
		delete(s.chat.permHandles, id)
	}
	for _, tr := range s.pending {
		tr.ClearPermission(id)
	}
}

// adoptPendingTranscript retrieves and adopts any early buffered events for
// info.ID, discards orphaned pending entries, and seeds Options from info when
// no newer config_option_update has already populated them.
func (s *aiChatState) adoptPendingTranscript(info agents.ChatInfo) *agents.Transcript {
	var tr *agents.Transcript
	if s.pending != nil {
		tr = s.pending[info.ID]
		clear(s.pending)
	}
	if tr == nil {
		tr = &agents.Transcript{}
	}
	if len(tr.Options) == 0 && len(info.Options) > 0 {
		tr.SetOptions(info.Options)
	}
	return tr
}

// applyOpenResult reconciles an asynchronous Open/Resume response against the
// current generation. It returns stale=true if the caller must discard/close
// the opened chat.
func (s *aiChatState) applyOpenResult(gen uint64, info agents.ChatInfo, err error) (stale bool) {
	if gen != s.gen || s.chat == nil {
		if info.ID != "" && s.pending != nil {
			delete(s.pending, info.ID)
		}
		return true
	}
	if err != nil {
		clear(s.pending)
		return false
	}
	s.chat.info = info
	s.chat.transcript = s.adoptPendingTranscript(info)
	s.chat.status = aiChatReady
	s.chat.errMsg = ""
	s.chat.authErr = nil
	s.chat.authBusy = false
	s.chat.authErrMsg = ""
	s.chat.autoScroll = true
	s.chat.wantScrollBottom = true
	return false
}

// pendingPermissionCount counts unresolved permission requests in the active chat.
func (s *aiChatState) pendingPermissionCount() int {
	if s.chat == nil || s.chat.transcript == nil {
		return 0
	}
	n := 0
	for _, entry := range s.chat.transcript.Entries {
		if entry.Tool != nil && entry.Tool.Permission != nil {
			n++
		}
	}
	return n
}

func (w *Workbench) aiPendingPermissionCount() int {
	return w.ai.pendingPermissionCount()
}

// --- Options bar view model ---

// aiOptionsModel partitions ACP ConfigOptions into the three primary selectors
// (model, thought_level, mode) and the overflow "More Options" list.
type aiOptionsModel struct {
	Model        *acp.ConfigOption
	ThoughtLevel *acp.ConfigOption
	Mode         *acp.ConfigOption
	More         []acp.ConfigOption
}

// aiOptionChoice is one flattened selectable value in an option dropdown.
type aiOptionChoice struct {
	Value       string
	Name        string
	Description string
	Selected    bool
}

// aiOptionRow is either a group header or a selectable choice in an option menu.
type aiOptionRow struct {
	IsHeader bool
	Header   string
	Choice   aiOptionChoice
}

// buildAIOptionsModel splits session options by category into the three primary
// selectors and any remaining select options for the More Options menu.
func buildAIOptionsModel(opts []acp.ConfigOption) aiOptionsModel {
	var m aiOptionsModel
	for i := range opts {
		opt := opts[i]
		if opt.Type != "select" {
			continue
		}
		if len(opt.Values()) == 0 {
			continue
		}
		copyOpt := opt
		switch opt.Category {
		case "model":
			if m.Model == nil {
				m.Model = &copyOpt
			} else {
				m.More = append(m.More, copyOpt)
			}
		case "thought_level":
			if m.ThoughtLevel == nil {
				m.ThoughtLevel = &copyOpt
			} else {
				m.More = append(m.More, copyOpt)
			}
		case "mode":
			if m.Mode == nil {
				m.Mode = &copyOpt
			} else {
				m.More = append(m.More, copyOpt)
			}
		default:
			m.More = append(m.More, copyOpt)
		}
	}
	return m
}

// aiOptionCurrentValue returns the string current value of a select ConfigOption.
func aiOptionCurrentValue(opt acp.ConfigOption) string {
	if s, ok := opt.CurrentValue.(string); ok {
		return s
	}
	if opt.CurrentValue == nil {
		return ""
	}
	return fmt.Sprint(opt.CurrentValue)
}

// aiOptionCurrentLabel finds the human-readable display name for opt's current
// value, falling back to the raw value or the option name.
func aiOptionCurrentLabel(opt acp.ConfigOption) string {
	cur := aiOptionCurrentValue(opt)
	if cur != "" {
		for _, v := range opt.Values() {
			if v.Value == cur {
				if v.Name != "" {
					return v.Name
				}
				return v.Value
			}
		}
		return cur
	}
	return opt.Name
}

// flattenAIOptionRows flattens flat options and grouped options into menu rows,
// inserting group headers before each non-empty group.
func flattenAIOptionRows(opt acp.ConfigOption) []aiOptionRow {
	cur := aiOptionCurrentValue(opt)
	rows := make([]aiOptionRow, 0, len(opt.Options)+len(opt.Groups)*2)
	for _, o := range opt.Options {
		name := o.Name
		if name == "" {
			name = o.Value
		}
		rows = append(rows, aiOptionRow{
			Choice: aiOptionChoice{
				Value:       o.Value,
				Name:        name,
				Description: o.Description,
				Selected:    o.Value == cur,
			},
		})
	}
	for _, g := range opt.Groups {
		if len(g.Options) == 0 {
			continue
		}
		if g.Name != "" {
			rows = append(rows, aiOptionRow{IsHeader: true, Header: g.Name})
		}
		for _, o := range g.Options {
			name := o.Name
			if name == "" {
				name = o.Value
			}
			rows = append(rows, aiOptionRow{
				Choice: aiOptionChoice{
					Value:       o.Value,
					Name:        name,
					Description: o.Description,
					Selected:    o.Value == cur,
				},
			})
		}
	}
	return rows
}

// --- Usage formatting ---

// formatAITokenCount formats a token count compactly using k and M suffixes
// (e.g. 512 -> "512", 12340 -> "12.3k", 1000000 -> "1M").
func formatAITokenCount(n int64) string {
	if n < 0 {
		n = 0
	}
	if n < 1000 {
		return strconv.FormatInt(n, 10)
	}
	// Avoid rendering "1000k" when rounding pushes a value >= 999,950 into 1M.
	if n >= 999_950 {
		return formatScaledUnit(float64(n)/1_000_000, "M")
	}
	return formatScaledUnit(float64(n)/1_000, "k")
}

func formatScaledUnit(v float64, suffix string) string {
	rounded := math.Round(v*10) / 10
	if rounded >= 100 {
		return strconv.FormatInt(int64(math.Round(v)), 10) + suffix
	}
	if rounded == math.Trunc(rounded) {
		return strconv.FormatInt(int64(rounded), 10) + suffix
	}
	return strconv.FormatFloat(rounded, 'f', 1, 64) + suffix
}

// formatAIUsageShort returns the compact context bar text (e.g. "12.3k / 1M").
func formatAIUsageShort(u *acp.UpdateUsage) string {
	if u == nil {
		return ""
	}
	used := formatAITokenCount(u.Used)
	if u.Size > 0 {
		return used + " / " + formatAITokenCount(u.Size)
	}
	return used
}

// formatAIUsageTooltip returns the detailed tooltip with exact counts and
// optional cumulative cost.
func formatAIUsageTooltip(u *acp.UpdateUsage) string {
	if u == nil {
		return ""
	}
	used := formatIntWithCommas(u.Used)
	cost := formatAICost(u.Cost)
	if u.Size > 0 {
		size := formatIntWithCommas(u.Size)
		if cost != "" {
			return locales.AiUsageTooltipWithCost(used, size, cost)
		}
		return locales.AiUsageTooltip(used, size)
	}
	if cost != "" {
		return locales.AiUsageTooltipUsedWithCost(used, cost)
	}
	return locales.AiUsageTooltipUsedOnly(used)
}

func formatIntWithCommas(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
	}
	for i := rem; i < len(s); i += 3 {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func formatAICost(c *acp.UsageCost) string {
	if c == nil {
		return ""
	}
	cur := strings.TrimSpace(c.Currency)
	amount := strconv.FormatFloat(c.Amount, 'f', 4, 64)
	if cur == "" || strings.EqualFold(cur, "USD") {
		return "$" + amount
	}
	return amount + " " + cur
}

// --- Tool call icons, status mapping, and permission defaults ---

// aiToolTone identifies the semantic color role of a tool call status.
type aiToolTone int

const (
	aiToneMuted aiToolTone = iota
	aiToneRunning
	aiToneSuccess
	aiToneDanger
)

// aiToolKindIcon maps an ACP tool call kind to its Lucide SVG icon.
func aiToolKindIcon(kind string) *ui.SVG {
	switch kind {
	case "read":
		return icons.OpenFile
	case "edit":
		return icons.Edit
	case "delete":
		return icons.Delete
	case "move":
		return icons.Move
	case "search":
		return icons.Search
	case "execute":
		return icons.Terminal
	case "think":
		return icons.Brain
	case "fetch":
		return icons.Globe
	default:
		return icons.Wrench
	}
}

// aiToolKindFallbackTitle returns a localized fallback title when a tool call
// has no explicit Title.
func aiToolKindFallbackTitle(kind string) string {
	switch kind {
	case "read":
		return locales.AiToolKindRead()
	case "edit":
		return locales.AiToolKindEdit()
	case "delete":
		return locales.AiToolKindDelete()
	case "move":
		return locales.AiToolKindMove()
	case "search":
		return locales.AiToolKindSearch()
	case "execute":
		return locales.AiToolKindExecute()
	case "think":
		return locales.AiToolKindThink()
	case "fetch":
		return locales.AiToolKindFetch()
	default:
		return locales.AiToolDefaultTitle()
	}
}

// aiToolStatusVisual maps an ACP tool call status to its status icon, semantic
// color tone, and whether it should display a spinner.
func aiToolStatusVisual(status string) (icon *ui.SVG, tone aiToolTone, spinning bool) {
	switch status {
	case "in_progress":
		return nil, aiToneRunning, true
	case "completed":
		return icons.Check, aiToneSuccess, false
	case "failed":
		return icons.Close, aiToneDanger, false
	default:
		return icons.Circle, aiToneMuted, false
	}
}

func aiToolStatusLabel(status string) string {
	switch status {
	case "in_progress":
		return locales.AiToolRunning()
	case "completed":
		return locales.AiToolCompleted()
	case "failed":
		return locales.AiToolFailed()
	default:
		return locales.AiToolPending()
	}
}

// aiPermissionDefaultFocusIndex picks which permission option receives initial
// focus: the first reject_once option, else the first reject* option, else 0.
func aiPermissionDefaultFocusIndex(options []acp.PermissionOption) int {
	if len(options) == 0 {
		return -1
	}
	for i, opt := range options {
		if opt.Kind == "reject_once" {
			return i
		}
	}
	for i, opt := range options {
		if strings.HasPrefix(opt.Kind, "reject") {
			return i
		}
	}
	return 0
}

// aiPermissionOptionIsSecondary reports whether a permission option should use
// secondary styling (reject_once / reject_always) rather than normal styling.
func aiPermissionOptionIsSecondary(kind string) bool {
	return kind == "reject_once" || kind == "reject_always" || strings.HasPrefix(kind, "reject")
}

// --- Reference deduplication ---

// dedupAIRefs appends added refs to existing without duplicates. Matching
// RefSelection or RefDiff updates the stored text in place.
func dedupAIRefs(existing []agents.Ref, added ...agents.Ref) []agents.Ref {
	out := slices.Clone(existing)
	for _, ref := range added {
		if ref.Path == "" && ref.Kind != agents.RefProject {
			continue
		}
		if ref.Path != "" {
			ref.Path = filepath.Clean(ref.Path)
		}
		idx := -1
		for i, cur := range out {
			if sameAIRef(cur, ref) {
				idx = i
				break
			}
		}
		if idx >= 0 {
			if ref.Kind == agents.RefSelection || ref.Kind == agents.RefDiff {
				out[idx].Text = ref.Text
			}
			continue
		}
		out = append(out, ref)
	}
	return out
}

func sameAIRef(a, b agents.Ref) bool {
	if a.Kind != b.Kind {
		return false
	}
	samePath := (a.Path == "" && b.Path == "") || (a.Path != "" && b.Path != "" && fsutil.EqualPath(a.Path, b.Path))
	if !samePath {
		return false
	}
	if a.Kind == agents.RefSelection {
		return a.StartLine == b.StartLine && a.EndLine == b.EndLine
	}
	return true
}

// aiAddRefs deduplicates refs into the composer, opens the AI panel, and
// focuses the chat input. Designed for reuse by F30-3 context actions.
func (w *Workbench) aiAddRefs(refs ...agents.Ref) {
	if len(refs) == 0 {
		return
	}
	w.ai.refs = dedupAIRefs(w.ai.refs, refs...)
	w.aiOpen = true
	w.ai.focusInput = true
}

// --- Compact unified diff builder for tool call cards ---

type aiDiffLine struct {
	Kind byte // ' ', '-', '+', '@'
	Text string
}

// buildCompactUnifiedDiff builds a compact unified diff with contextLines of
// surrounding context around each changed hunk using gitx.LineChanges.
func buildCompactUnifiedDiff(oldText, newText string, contextLines int) []aiDiffLine {
	oldLines := splitDiffLines(oldText)
	newLines := splitDiffLines(newText)
	hunks := gitx.LineChanges(oldText, newText)
	if len(hunks) == 0 {
		return nil
	}
	if contextLines < 0 {
		contextLines = 0
	}
	var out []aiDiffLine
	// Group hunks whose context windows overlap.
	for i := 0; i < len(hunks); {
		j := i + 1
		for j < len(hunks) {
			prevEnd := hunks[j-1].BaseStart + hunks[j-1].BaseCount
			if hunks[j].BaseStart-prevEnd > contextLines*2 {
				break
			}
			j++
		}
		first, last := hunks[i], hunks[j-1]
		oldStart := max(0, first.BaseStart-contextLines)
		oldEnd := min(len(oldLines), last.BaseStart+last.BaseCount+contextLines)
		newStart := max(0, first.Start-contextLines)
		newEnd := min(len(newLines), last.Start+last.Count+contextLines)
		out = append(out, aiDiffLine{
			Kind: '@',
			Text: fmt.Sprintf("@@ -%d,%d +%d,%d @@", oldStart+1, oldEnd-oldStart, newStart+1, newEnd-newStart),
		})
		curOld := oldStart
		for k := i; k < j; k++ {
			h := hunks[k]
			for curOld < h.BaseStart && curOld < len(oldLines) {
				out = append(out, aiDiffLine{Kind: ' ', Text: oldLines[curOld]})
				curOld++
			}
			for oi := h.BaseStart; oi < h.BaseStart+h.BaseCount && oi < len(oldLines); oi++ {
				out = append(out, aiDiffLine{Kind: '-', Text: oldLines[oi]})
			}
			for ni := h.Start; ni < h.Start+h.Count && ni < len(newLines); ni++ {
				out = append(out, aiDiffLine{Kind: '+', Text: newLines[ni]})
			}
			curOld = h.BaseStart + h.BaseCount
		}
		for curOld < oldEnd && curOld < len(oldLines) {
			out = append(out, aiDiffLine{Kind: ' ', Text: oldLines[curOld]})
			curOld++
		}
		i = j
	}
	return out
}

func splitDiffLines(text string) []string {
	if text == "" {
		return nil
	}
	text = normalizeBufferText(text)
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
