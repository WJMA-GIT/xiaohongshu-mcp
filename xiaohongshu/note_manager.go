package xiaohongshu

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
	"github.com/sirupsen/logrus"
)

type NoteManagerAction struct {
	page *rod.Page
}

type NoteSummary struct {
	Index     int    `json:"index"`
	NoteID    string `json:"note_id,omitempty"`
	Title     string `json:"title,omitempty"`
	Status    string `json:"status,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
	URL       string `json:"url,omitempty"`
}

type DeleteNoteOptions struct {
	Keyword string
	NoteID  string
	Title   string
	Index   int
}

const (
	urlOfNoteManager = "https://creator.xiaohongshu.com/new/note-manager?source=official"
)

func NewNoteManagerAction(page *rod.Page) (*NoteManagerAction, error) {
	pp := page.Timeout(300 * time.Second)

	// 使用更稳健的导航和等待策略
	if err := pp.Navigate(urlOfNoteManager); err != nil {
		return nil, fmt.Errorf("导航到笔记管理页面失败: %w", err)
	}

	if err := pp.WaitLoad(); err != nil {
		logrus.Warnf("等待笔记管理页面加载出现问题: %v，继续尝试", err)
	}
	time.Sleep(1 * time.Second)

	if err := pp.WaitDOMStable(time.Second, 0.1); err != nil {
		logrus.Warnf("等待笔记管理页面 DOM 稳定出现问题: %v，继续尝试", err)
	}
	time.Sleep(1 * time.Second)

	if err := waitNoteManagerReady(pp); err != nil {
		logrus.Warnf("等待笔记管理页面可交互失败: %v", err)
	}
	time.Sleep(1 * time.Second)

	return &NoteManagerAction{page: pp}, nil
}

func DeleteNoteAction(page *rod.Page) *NoteManagerAction {
	action, err := NewNoteManagerAction(page)
	if err != nil {
		logrus.Warnf("初始化笔记管理页面失败: %v", err)
		return &NoteManagerAction{page: page.Timeout(300 * time.Second)}
	}
	return action
}

func (n *NoteManagerAction) ListNotes(ctx context.Context, keyword string) ([]NoteSummary, error) {
	page := n.page.Context(ctx)

	if keyword != "" {
		if err := applyNoteSearch(page, keyword); err != nil {
			return nil, err
		}
	}

	time.Sleep(1 * time.Second)

	notes, err := readNoteSummaries(page)
	if err != nil {
		return nil, err
	}

	return notes, nil
}

func (n *NoteManagerAction) DeleteNote(ctx context.Context, opts DeleteNoteOptions) (NoteSummary, []NoteSummary, error) {
	page := n.page.Context(ctx)

	notes, err := n.ListNotes(ctx, opts.Keyword)
	if err != nil {
		return NoteSummary{}, nil, err
	}

	targetIndex, target, err := pickTargetNote(notes, opts)
	if err != nil {
		return NoteSummary{}, notes, err
	}

	if err := clickDeleteButton(page, targetIndex); err != nil {
		return NoteSummary{}, notes, err
	}

	if err := confirmNoteDelete(page); err != nil {
		return NoteSummary{}, notes, err
	}

	page.MustWaitStable()
	time.Sleep(1 * time.Second)

	return target, notes, nil
}

func applyNoteSearch(page *rod.Page, keyword string) error {
	searchInput, err := findNoteSearchInput(page)
	if err != nil {
		return err
	}

	if err := searchInput.SelectAllText(); err != nil {
		logrus.Warnf("选择搜索框文本失败: %v", err)
	}

	if err := searchInput.Input(keyword); err != nil {
		return fmt.Errorf("输入搜索关键词失败: %w", err)
	}

	ka, err := searchInput.KeyActions()
	if err != nil {
		return fmt.Errorf("创建搜索输入键盘操作失败: %w", err)
	}
	if err := ka.Press(input.Enter).Do(); err != nil {
		return fmt.Errorf("触发搜索失败: %w", err)
	}

	time.Sleep(1 * time.Second)
	page.MustWaitStable()

	return nil
}

func findNoteSearchInput(page *rod.Page) (*rod.Element, error) {
	selectors := []string{
		`input.d-text[placeholder*="搜索已发布笔记"]`,
		`input.d-text[placeholder*="搜索"]`,
		`input.d-text[placeholder*="笔记"]`,
		`input.d-text[placeholder*="标题"]`,
		`input.d-text[placeholder*="关键词"]`,
		`input[placeholder*="搜索"]`,
		`input[type="search"]`,
	}

	for _, selector := range selectors {
		elem, err := page.Element(selector)
		if err == nil && elem != nil {
			return elem, nil
		}
	}

	return nil, fmt.Errorf("未找到笔记管理页面搜索框")
}

func waitNoteManagerReady(page *rod.Page) error {
	selector := `input.d-text[placeholder*="搜索"]`
	elem := page.MustElement(selector)
	if err := elem.WaitVisible(); err != nil {
		return fmt.Errorf("等待笔记管理搜索框出现失败: %w", err)
	}
	return nil
}

var noteCardSelectors = []string{
	`div.note-item`,
	`[class*="note-item"]`,
	`div.note-card`,
	`[class*="note-card"]`,
	`[data-note-id]`,
	`[data-noteid]`,
}

var noteDeleteSelectors = []string{
	`span.control.data-del`,
	`span.data-del`,
	`[class*="data-del"]`,
	`.control .del`,
	`[class*="delete"]`,
}

// waitNoteListLoaded 笔记列表是异步渲染的，只等搜索框出现就开读会读到空列表
func waitNoteListLoaded(page *rod.Page, timeout time.Duration) int {
	deadline := time.Now().Add(timeout)
	for {
		cards, _ := page.Elements(strings.Join(noteCardSelectors, ","))
		if len(cards) > 0 {
			return len(cards)
		}
		if time.Now().After(deadline) {
			return 0
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func fillNoteSummary(note *NoteSummary, card *rod.Element) {
	for _, attr := range []string{"data-note-id", "data-id", "data-noteid"} {
		if val, err := card.Attribute(attr); err == nil && val != nil && *val != "" {
			note.NoteID = *val
			break
		}
	}
	if note.NoteID == "" {
		if impression, err := card.Attribute("data-impression"); err == nil && impression != nil {
			note.NoteID = extractNoteIDFromImpression(*impression)
		}
	}
	note.Title = elemText(card, ".title")
	if note.Title == "" {
		note.Title = elemText(card, "[class*='title']")
	}
	note.Status = elemText(card, ".permission_msg")
	note.UpdatedAt = elemText(card, ".time")
	if link, err := card.Element("a[href]"); err == nil && link != nil {
		if href, err := link.Attribute("href"); err == nil && href != nil {
			note.URL = *href
		}
	}
}

// findVisibleNoteCards 返回当前页面上真正能看到的笔记卡片
func findVisibleNoteCards(page *rod.Page) []*rod.Element {
	for _, sel := range noteCardSelectors {
		cards, err := page.Elements(sel)
		if err != nil || len(cards) == 0 {
			continue
		}
		out := make([]*rod.Element, 0, len(cards))
		for _, c := range cards {
			if v, err := c.Visible(); err == nil && v {
				out = append(out, c)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func readNoteSummaries(page *rod.Page) ([]NoteSummary, error) {
	waitNoteListLoaded(page, 20*time.Second)

	cards := findVisibleNoteCards(page)
	if len(cards) == 0 {
		// 老页面结构：直接找删除按钮，每个按钮对应一条笔记
		buttons := findDeleteButtons(page)
		if len(buttons) == 0 {
			logrus.Warn("笔记列表为空（卡片和删除按钮都没找到）")
			return nil, nil
		}
		notes := make([]NoteSummary, 0, len(buttons))
		for idx, btn := range buttons {
			note := NoteSummary{Index: idx + 1}
			if card, err := findNoteCard(btn); err == nil && card != nil {
				fillNoteSummary(&note, card)
			}
			notes = append(notes, note)
		}
		return notes, nil
	}

	notes := make([]NoteSummary, 0, len(cards))
	for idx, card := range cards {
		note := NoteSummary{Index: idx + 1}
		fillNoteSummary(&note, card)
		notes = append(notes, note)
	}
	return notes, nil
}

func findDeleteButtons(page *rod.Page) []*rod.Element {
	for _, sel := range noteDeleteSelectors {
		els, err := page.Elements(sel)
		if err == nil && len(els) > 0 {
			return els
		}
	}
	return nil
}

// findNoteCard 从删除按钮向上查找最近的笔记卡片容器
// go-rod 没有原生的 closest API，通过「打标记 → 定位 → 清除标记」的方式实现
func findNoteCard(btn *rod.Element) (*rod.Element, error) {
	return findNoteCardByJS(btn)
}

// findNoteCardByJS 通过 JS 找到笔记卡片，返回对应的 rod.Element
// go-rod 的 Eval 不传参数，JS 中用 this 引用当前元素
func findNoteCardByJS(btn *rod.Element) (*rod.Element, error) {
	// 给卡片元素打上临时标记，再用 go-rod 定位
	const marker = "__rod_note_card__"
	_, err := btn.Eval(fmt.Sprintf(`() => {
		const card = this.closest('.note') || this.closest('[data-note-id]') || this.closest('[data-id]') || this.closest('[data-noteid]');
		if (card) { card.setAttribute('%s', '1'); }
		return card !== null;
	}`, marker))
	if err != nil {
		return nil, fmt.Errorf("标记笔记卡片失败: %w", err)
	}

	card, err := btn.Page().Element(fmt.Sprintf("[%s]", marker))
	if err != nil {
		return nil, fmt.Errorf("定位笔记卡片失败: %w", err)
	}

	// 清除临时标记
	_, _ = card.Eval(fmt.Sprintf(`() => this.removeAttribute('%s')`, marker))

	return card, nil
}

// elemText 在指定容器内查找子元素并返回其文本，找不到时返回空字符串
func elemText(parent *rod.Element, selector string) string {
	el, err := parent.Element(selector)
	if err != nil || el == nil {
		return ""
	}
	text, err := el.Text()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

// extractNoteIDFromImpression 从 data-impression 属性值中解析 noteId
func extractNoteIDFromImpression(impression string) string {
	const prefix = `noteId":"`
	idx := strings.Index(impression, prefix)
	if idx == -1 {
		return ""
	}
	start := idx + len(prefix)
	end := strings.Index(impression[start:], `"`)
	if end == -1 {
		return ""
	}
	return impression[start : start+end]
}

func pickTargetNote(notes []NoteSummary, opts DeleteNoteOptions) (int, NoteSummary, error) {
	if len(notes) == 0 {
		return 0, NoteSummary{}, fmt.Errorf("笔记列表为空，无法删除")
	}

	if opts.NoteID != "" {
		for _, note := range notes {
			if note.NoteID == opts.NoteID {
				return note.Index, note, nil
			}
		}
		return 0, NoteSummary{}, fmt.Errorf("未找到匹配 note_id=%s 的笔记", opts.NoteID)
	}

	if opts.Title != "" {
		for _, note := range notes {
			if strings.Contains(note.Title, opts.Title) {
				return note.Index, note, nil
			}
		}
		return 0, NoteSummary{}, fmt.Errorf("未找到标题包含 %s 的笔记", opts.Title)
	}

	if opts.Index > 0 {
		for _, note := range notes {
			if note.Index == opts.Index {
				return note.Index, note, nil
			}
		}
		return 0, NoteSummary{}, fmt.Errorf("未找到 index=%d 的笔记", opts.Index)
	}

	return 0, NoteSummary{}, fmt.Errorf("缺少删除目标，请提供 note_id、title 或 index")
}

func clickDeleteButton(page *rod.Page, targetIndex int) error {
	cards, err := page.Elements("div.note-card")
	if err != nil || len(cards) == 0 {
		return fmt.Errorf("笔记卡片列表为空")
	}
	if targetIndex <= 0 || targetIndex > len(cards) {
		return fmt.Errorf("删除目标 index=%d 超出范围，卡片=%d", targetIndex, len(cards))
	}

	card := cards[targetIndex-1]
	// 操作区 hover 才显示
	_ = card.Hover()
	time.Sleep(400 * time.Millisecond)

	label, err := markDeleteButton(page, targetIndex-1)
	if err != nil {
		return err
	}
	logrus.Infof("第 %d 条笔记的删除入口：%s", targetIndex, label)

	el, err := page.Element("[__rod_del__]")
	if err != nil {
		return fmt.Errorf("定位删除按钮失败: %w", err)
	}
	if err := el.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return fmt.Errorf("点击删除按钮失败: %w", err)
	}
	_, _ = page.Eval(`() => document.querySelectorAll('[__rod_del__]').forEach(e => e.removeAttribute('__rod_del__'))`)
	return nil
}

// markDeleteButton 在第 idx 个卡片的操作区里找到删除入口并打标记
// 真实结构：div.note-card > .note-card__actions > 若干无固定 class 的按钮
func markDeleteButton(page *rod.Page, idx int) (string, error) {
	const js = `(idx) => {
		document.querySelectorAll('[__rod_del__]').forEach((e) => e.removeAttribute('__rod_del__'));
		const cards = document.querySelectorAll('div.note-card');
		const card = cards[idx];
		if (!card) return 'no-card';
		const actions = card.querySelector('.note-card__actions') || card;
		const cands = Array.from(actions.querySelectorAll('*')).filter(
			(e) => (e.innerText || '').trim().length > 0 && (e.innerText || '').trim().length < 8
		);
		let del = cands.find((e) => (e.innerText || '').includes('删除'));
		if (!del) {
			const titled = Array.from(actions.querySelectorAll('[title],[aria-label],[alt]')).find((e) =>
				/删除|delete/i.test(
					(e.getAttribute('title') || '') + (e.getAttribute('aria-label') || '') + (e.getAttribute('alt') || '')
				)
			);
			if (titled) del = titled;
		}
		if (!del && cands.length) del = cands[cands.length - 1];
		if (!del) return 'no-btn';
		del.setAttribute('__rod_del__', '1');
		return ((del.innerText || '').trim() || del.className || 'marked').toString();
	}`
	raw, err := page.Eval(js, idx)
	if err != nil {
		return "", fmt.Errorf("标记删除按钮失败: %w", err)
	}
	label := raw.Value.Str()
	if label == "no-card" || label == "no-btn" || label == "" {
		return "", fmt.Errorf("卡片里找不到删除入口（%s）", label)
	}
	return label, nil
}

// NoteManagerProbe 笔记管理页的结构快照，用来在拿不到列表时定位真实选择器
type NoteManagerProbe struct {
	URL           string   `json:"url"`
	Cards         int      `json:"cards"`
	DeleteButtons int      `json:"delete_buttons"`
	CardClasses   []string `json:"card_classes"`
	ButtonClasses []string `json:"button_classes"`
	AllClasses    []string `json:"all_classes"`
	CardHTML      string   `json:"card_html,omitempty"`
	ActionsHTML   string   `json:"actions_html,omitempty"`
}

func ProbeNoteManager(page *rod.Page) (*NoteManagerProbe, error) {
	waitNoteListLoaded(page, 20*time.Second)

	out := &NoteManagerProbe{URL: page.MustInfo().URL}
	out.Cards = len(findVisibleNoteCards(page))
	out.DeleteButtons = len(findDeleteButtons(page))

	const grab = `() => {
		const cls = (el) => (el.className || '').toString().trim();
		const cards = Array.from(document.querySelectorAll('div.note-card')).slice(0, 8).map(cls);
		const btns = Array.from(document.querySelectorAll('.note-card__actions *')).slice(0, 12).map(cls);
		const all = Array.from(document.querySelectorAll('div[class],span[class]')).slice(0, 60).map(cls).filter(Boolean);
		const card = document.querySelector('div.note-card');
		const actions = document.querySelector('.note-card__actions');
		return {
			cards: cards,
			btns: btns,
			all: all,
			card_html: card ? card.outerHTML.slice(0, 3000) : '',
			actions_html: actions ? actions.outerHTML.slice(0, 2000) : '',
		};
	}`
	raw, err := page.Eval(grab)
	if err == nil && raw != nil {
		collect := func(key string, dst *[]string) {
			arr, ok := raw.Value.Get(key).Val().([]interface{})
			if !ok {
				return
			}
			for _, item := range arr {
				if str, ok := item.(string); ok && str != "" {
					*dst = append(*dst, str)
				}
			}
		}
		collect("cards", &out.CardClasses)
		collect("btns", &out.ButtonClasses)
		collect("all", &out.AllClasses)
		out.CardHTML = raw.Value.Get("card_html").Str()
		out.ActionsHTML = raw.Value.Get("actions_html").Str()
	}
	return out, nil
}

func confirmNoteDelete(page *rod.Page) error {
	time.Sleep(800 * time.Millisecond)

	_, modal, err := page.Has("div[role='dialog'], div.d-modal, div.modal")
	if err != nil {
		logrus.Warnf("检查删除确认弹窗失败: %v", err)
		return nil
	}
	if modal == nil {
		return nil
	}

	confirmBtn, err := modal.Element("button.confirm-btn")
	if err == nil && confirmBtn != nil {
		if err := confirmBtn.Click(proto.InputMouseButtonLeft, 1); err != nil {
			return fmt.Errorf("点击删除确认按钮失败: %w", err)
		}
		return nil
	}

	buttons, err := modal.Elements("button")
	if err != nil {
		buttons, err = page.Elements("button")
		if err != nil {
			return fmt.Errorf("查找确认删除按钮失败: %w", err)
		}
	}

	for _, btn := range buttons {
		text, err := btn.Text()
		if err != nil {
			continue
		}
		text = strings.TrimSpace(text)
		if text == "确定" || text == "确认" || strings.Contains(text, "确定") {
			if err := btn.Click(proto.InputMouseButtonLeft, 1); err != nil {
				return fmt.Errorf("点击删除确认按钮失败: %w", err)
			}
			return nil
		}
	}

	return fmt.Errorf("未找到删除确认按钮")
}
