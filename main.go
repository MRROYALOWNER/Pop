package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
	qrcode "github.com/skip2/go-qrcode"
)

const activeWindow = 30 * time.Second

var (
	botToken      = env("9092954772:AAFpq9_MDc5hDzcNCQOXkg12e7vPEJX5_dw", "")
	superAdminID  = envInt64("5300458939", 0)
	defaultUPI    = env("UPI_ID", "ugeshgautam4@okiciciI")
	defaultOwner  = env("OWNER_HANDLE", "@CORN_HELP")
	payeeName     = env("PAYEE_NAME", "UGESH YT")
	dataDir       = env("DATA_DIR", ".")
	db            *sql.DB
	stateMu       sync.RWMutex
	userSessions  = map[int64]Session{}
	adminStates   = map[int64]State{}
	activeMu      sync.Mutex
	activeUsers   = map[int64]time.Time{}
	peakActive    int
	broadcastMu   sync.Mutex
	broadcastStop bool
)

type Session struct {
	Stage, ProductID string
	Amount           int64
}
type State struct {
	Step, ProductID, Title, Link string
	Price, MediaCount            int64
	Category                     string
}

type API struct {
	Token  string
	Client *http.Client
}

var tg = &API{}

type Response struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	Description string          `json:"description"`
}
type Update struct {
	UpdateID int       `json:"update_id"`
	Message  *Message  `json:"message,omitempty"`
	Callback *Callback `json:"callback_query,omitempty"`
}
type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}
type Chat struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Type     string `json:"type"`
}
type Entity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}
type PhotoSize struct {
	FileID string `json:"file_id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}
type Video struct {
	FileID string `json:"file_id"`
}
type Message struct {
	MessageID       int         `json:"message_id"`
	From            *User       `json:"from,omitempty"`
	Chat            Chat        `json:"chat"`
	Text            string      `json:"text,omitempty"`
	Caption         string      `json:"caption,omitempty"`
	Entities        []Entity    `json:"entities,omitempty"`
	CaptionEntities []Entity    `json:"caption_entities,omitempty"`
	Photo           []PhotoSize `json:"photo,omitempty"`
	Video           *Video      `json:"video,omitempty"`
}
type Callback struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message,omitempty"`
	Data    string   `json:"data"`
}
type Button struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}
type Markup struct {
	InlineKeyboard  [][]Button `json:"inline_keyboard,omitempty"`
	Keyboard        [][]string `json:"keyboard,omitempty"`
	ResizeKeyboard  bool       `json:"resize_keyboard,omitempty"`
	OneTimeKeyboard bool       `json:"one_time_keyboard,omitempty"`
	RemoveKeyboard  bool       `json:"remove_keyboard,omitempty"`
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func envInt64(k string, d int64) int64 {
	v := env(k, "")
	if v == "" {
		return d
	}
	n, e := strconv.ParseInt(v, 10, 64)
	if e != nil {
		return d
	}
	return n
}
func esc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}
func init() { rand.Seed(time.Now().UnixNano()) }

func (a *API) call(method string, payload any) (json.RawMessage, error) {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest("POST", "https://api.telegram.org/bot"+a.Token+"/"+method, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out Response
	if err = json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, fmt.Errorf("telegram %s: %s", method, out.Description)
	}
	return out.Result, nil
}
func (a *API) sendMessage(chat int64, text string, markup *Markup) (*Message, error) {
	p := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true}
	if markup != nil {
		p["reply_markup"] = markup
	}
	r, e := a.call("sendMessage", p)
	if e != nil {
		return nil, e
	}
	var m Message
	e = json.Unmarshal(r, &m)
	return &m, e
}
func (a *API) answerCallback(id, text string, alert bool) {
	_, _ = a.call("answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text, "show_alert": alert})
}
func (a *API) deleteMessage(chat int64, id int) {
	_, _ = a.call("deleteMessage", map[string]any{"chat_id": chat, "message_id": id})
}
func (a *API) editMarkup(chat int64, id int, m *Markup) {
	_, _ = a.call("editMessageReplyMarkup", map[string]any{"chat_id": chat, "message_id": id, "reply_markup": m})
}
func (a *API) editText(chat int64, id int, text string) {
	_, _ = a.call("editMessageText", map[string]any{"chat_id": chat, "message_id": id, "text": text, "parse_mode": "HTML", "disable_web_page_preview": true})
}
func (a *API) editCaption(chat int64, id int, caption string) {
	_, _ = a.call("editMessageCaption", map[string]any{"chat_id": chat, "message_id": id, "caption": caption, "parse_mode": "HTML"})
}

func multipartReq(method string, fields map[string]string, files map[string][]byte, names map[string]string) (*http.Request, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	for field, data := range files {
		part, e := w.CreateFormFile(field, names[field])
		if e != nil {
			return nil, e
		}
		_, e = part.Write(data)
		if e != nil {
			return nil, e
		}
	}
	w.Close()
	req, e := http.NewRequest("POST", "https://api.telegram.org/bot"+tg.Token+"/"+method, &b)
	if e != nil {
		return nil, e
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req, nil
}
func sendMultipart(method string, fields map[string]string, files map[string][]byte, names map[string]string) (json.RawMessage, error) {
	req, e := multipartReq(method, fields, files, names)
	if e != nil {
		return nil, e
	}
	resp, e := tg.Client.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	var r Response
	if e = json.NewDecoder(resp.Body).Decode(&r); e != nil {
		return nil, e
	}
	if !r.OK {
		return nil, fmt.Errorf("telegram %s: %s", method, r.Description)
	}
	return r.Result, nil
}
func (a *API) sendPhoto(chat int64, data []byte, caption string, markup *Markup) (*Message, error) {
	fields := map[string]string{"chat_id": strconv.FormatInt(chat, 10), "caption": caption, "parse_mode": "HTML"}
	if markup != nil {
		b, _ := json.Marshal(markup)
		fields["reply_markup"] = string(b)
	}
	r, e := sendMultipart("sendPhoto", fields, map[string][]byte{"photo": data}, map[string]string{"photo": "upi_qr.png"})
	if e != nil {
		return nil, e
	}
	var m Message
	e = json.Unmarshal(r, &m)
	return &m, e
}
func (a *API) sendVideo(chat int64, fileID, caption string, markup *Markup) error {
	p := map[string]any{"chat_id": chat, "video": fileID, "caption": caption, "parse_mode": "HTML"}
	if markup != nil {
		p["reply_markup"] = markup
	}
	_, e := a.call("sendVideo", p)
	return e
}
func (a *API) sendByMedia(chat int64, fileID, typ string) error {
	if typ == "photo" {
		_, e := a.call("sendPhoto", map[string]any{"chat_id": chat, "photo": fileID})
		return e
	}
	return a.sendVideo(chat, fileID, "", nil)
}

// sendMediaGroup sends 2-10 photos/videos as one Telegram album.
// Telegram does not support a media group with only one item, so callers
// should use sendByMedia for a single item.
func (a *API) sendMediaGroup(chat int64, items []struct{ FileID, Type string }) error {
	if len(items) < 2 || len(items) > 10 {
		return fmt.Errorf("media group requires 2-10 items")
	}
	media := make([]map[string]any, 0, len(items))
	for _, it := range items {
		typ := "video"
		if it.Type == "photo" {
			typ = "photo"
		}
		media = append(media, map[string]any{
			"type":  typ,
			"media": it.FileID,
		})
	}
	_, e := a.call("sendMediaGroup", map[string]any{
		"chat_id": chat,
		"media":   media,
	})
	return e
}

func initDB() error {
	if e := os.MkdirAll(dataDir, 0755); e != nil {
		return e
	}
	var e error
	db, e = sql.Open("sqlite3", filepath.Join(dataDir, "store.db"))
	if e != nil {
		return e
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	_, e = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`)
	if e != nil {
		return e
	}
	schema := `CREATE TABLE IF NOT EXISTS users(user_id INTEGER PRIMARY KEY,username TEXT,full_name TEXT,joined_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS admins(user_id INTEGER PRIMARY KEY);
CREATE TABLE IF NOT EXISTS products(product_id TEXT PRIMARY KEY,title TEXT,price INTEGER,delivery_link TEXT);
CREATE TABLE IF NOT EXISTS product_videos(id INTEGER PRIMARY KEY AUTOINCREMENT,product_id TEXT,file_id TEXT,media_type TEXT DEFAULT 'video');
CREATE TABLE IF NOT EXISTS demo_videos(id INTEGER PRIMARY KEY AUTOINCREMENT,file_id TEXT UNIQUE,media_type TEXT DEFAULT 'video');
CREATE TABLE IF NOT EXISTS orders(order_id INTEGER PRIMARY KEY AUTOINCREMENT,user_id INTEGER,product_id TEXT,amount INTEGER,status TEXT DEFAULT 'PENDING',screenshot_id TEXT,created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY,value TEXT);
CREATE TABLE IF NOT EXISTS license_keys(key_id INTEGER PRIMARY KEY AUTOINCREMENT,license_key TEXT UNIQUE,status TEXT DEFAULT 'ACTIVE',created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS payment_sessions(user_id INTEGER PRIMARY KEY,stage TEXT,product_id TEXT,amount INTEGER,updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP);`
	if _, e = db.Exec(schema); e != nil {
		return e
	}
	_, e = db.Exec(`INSERT OR IGNORE INTO admins(user_id) VALUES(?)`, superAdminID)
	if e != nil {
		return e
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM products`).Scan(&n)
	if n == 0 {
		_, e = db.Exec(`INSERT INTO products(product_id,title,price,delivery_link) VALUES ('pkg_1','All-in-One VIP Package',98,'https://t.me/your_vip_channel'),('pkg_2','1 Month Premium Access',98,'https://t.me/your_monthly_link'),('pkg_3','Mega Viral Video Bundle',98,'https://t.me/your_bundle_link'),('pkg_4','Lifetime Full Access Pass',98,'https://t.me/your_lifetime_link')`)
	}
	return e
}
func setting(k, d string) string {
	var v string
	if db.QueryRow(`SELECT value FROM settings WHERE key=?`, k).Scan(&v) != nil {
		return d
	}
	return v
}
func setSetting(k, v string) {
	_, _ = db.Exec(`INSERT OR REPLACE INTO settings(key,value) VALUES(?,?)`, k, v)
}
func admin(id int64) bool {
	if id == superAdminID {
		return true
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM admins WHERE user_id=?`, id).Scan(&n)
	return n > 0
}
func products() []struct {
	ID, Title, Link string
	Price           int64
} {
	rows, e := db.Query(`SELECT product_id,title,price,delivery_link FROM products ORDER BY rowid`)
	if e != nil {
		return nil
	}
	defer rows.Close()
	var out []struct {
		ID, Title, Link string
		Price           int64
	}
	for rows.Next() {
		var x struct {
			ID, Title, Link string
			Price           int64
		}
		_ = rows.Scan(&x.ID, &x.Title, &x.Price, &x.Link)
		out = append(out, x)
	}
	return out
}
func product(id string) (title string, price int64, link string, ok bool) {
	e := db.QueryRow(`SELECT title,price,delivery_link FROM products WHERE product_id=?`, id).Scan(&title, &price, &link)
	return title, price, link, e == nil
}
func markActive(id int64) {
	activeMu.Lock()
	activeUsers[id] = time.Now()
	n := 0
	for u, t := range activeUsers {
		if time.Since(t) <= activeWindow {
			n++
		} else {
			delete(activeUsers, u)
		}
	}
	if n > peakActive {
		peakActive = n
	}
	activeMu.Unlock()
}
func activeCount() int {
	activeMu.Lock()
	defer activeMu.Unlock()
	for u, t := range activeUsers {
		if time.Since(t) > activeWindow {
			delete(activeUsers, u)
		}
	}
	return len(activeUsers)
}
func register(u *User) {
	if u == nil {
		return
	}
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM users WHERE user_id=?`, u.ID).Scan(&n)
	if n == 0 {
		_, _ = db.Exec(`INSERT INTO users(user_id,username,full_name) VALUES(?,?,?)`, u.ID, u.Username, name)
		logChannel(fmt.Sprintf("👤 <b>New User Joined:</b> %s (@%s) [<code>%d</code>]", esc(name), esc(orNone(u.Username)), u.ID))
	}
}
func orNone(s string) string {
	if s == "" {
		return "None"
	}
	return s
}

var emojiCats = map[string][2]string{"welcome": {"👋 Welcome", "Member welcome/store messages"}, "buy": {"🛍️ Buy & Plans", "Plan selection and purchase messages"}, "payment": {"💳 Payment", "Payment instructions and QR messages"}, "proof": {"📸 Payment Proof", "Payment proof and verification messages"}, "success": {"🎉 Success", "Approved and completed messages"}, "error": {"❌ Error", "Rejected and error messages"}, "support": {"🚨 Support", "Guide and support messages"}}

func memberEmoji(cat, fallback string) string { return setting("member_emoji_char_"+cat, fallback) }
func customEmoji(cat string) string           { return setting("member_emoji_id_"+cat, "") }
func saveEmoji(cat string, m *Message) (bool, string) {
	var id string
	ents := m.Entities
	if len(ents) == 0 {
		ents = m.CaptionEntities
	}
	for _, e := range ents {
		if e.Type == "custom_emoji" && e.CustomEmojiID != "" {
			id = e.CustomEmojiID
			break
		}
	}
	if id == "" {
		return false, ""
	}
	vis := m.Text
	if vis == "" {
		vis = m.Caption
	}
	if len(vis) > 8 {
		vis = vis[:8]
	}
	if vis == "" {
		vis = "✨"
	}
	setSetting("member_emoji_id_"+cat, id)
	setSetting("member_emoji_char_"+cat, vis)
	return true, id
}
func emojiHTML(cat, fallback string) string {
	ch := memberEmoji(cat, fallback)
	id := customEmoji(cat)
	if id != "" {
		return fmt.Sprintf(`<tg-emoji emoji-id="%s">%s</tg-emoji>`, esc(id), ch)
	}
	return ch
}

func inline(rows ...[]Button) *Markup { return &Markup{InlineKeyboard: rows} }
func row(bs ...Button) []Button       { return bs }
func adminMarkup() *Markup {
	a1 := setting("auto_approve_1", "OFF")
	a2 := setting("auto_approve_2", "OFF")
	s2 := setting("enable_2nd_pay", "ON")
	rep := setting("report_btn_status", "ON")
	on := func(v string) string {
		if v == "ON" {
			return "🟢 ON"
		}
		return "🔴 OFF"
	}
	return inline(
		row(Button{Text: "⚡ 1st Auto-Approve: " + on(a1), CallbackData: "toggle_auto_app_1"}, Button{Text: "⚡ 2nd Auto-Approve: " + on(a2), CallbackData: "toggle_auto_app_2"}),
		row(Button{Text: "🔄 2nd Payment Step: " + on(s2), CallbackData: "toggle_enable_2nd_pay"}, Button{Text: "📊 Live Stats (30s)", CallbackData: "adm_menu_stats"}),
		row(Button{Text: "📜 Recent Orders", CallbackData: "adm_menu_logs"}, Button{Text: "📦 Manage Plans", CallbackData: "adm_menu_list"}),
		row(Button{Text: "➕ Add Plan", CallbackData: "adm_menu_add_prod"}, Button{Text: "✏️ Edit Plan", CallbackData: "adm_menu_edit_single_prod"}),
		row(Button{Text: "💰 Change Price", CallbackData: "adm_menu_price"}, Button{Text: "🔗 Edit Delivery Link", CallbackData: "adm_menu_edit_link"}),
		row(Button{Text: "🗑️ Delete Plan", CallbackData: "adm_menu_del_prod"}, Button{Text: "🧹 Remove All Plans", CallbackData: "adm_menu_remove_all_prod"}),
		row(Button{Text: "🎬 Add Demo Media", CallbackData: "adm_menu_add_vid"}, Button{Text: "🗑️ Remove Demo Media", CallbackData: "adm_menu_remove_vid"}),
		row(Button{Text: "📣 Broadcast", CallbackData: "adm_menu_broadcast"}, Button{Text: "💳 Change UPI", CallbackData: "adm_menu_change_upi"}),
		row(Button{Text: "👤 Owner Handle", CallbackData: "adm_menu_set_owner"}, Button{Text: "🚨 Report: " + rep, CallbackData: "adm_menu_toggle_report"}),
		row(Button{Text: "📝 Welcome 1", CallbackData: "adm_menu_edit_wel1"}, Button{Text: "📝 Welcome 2", CallbackData: "adm_menu_edit_wel2"}),
		row(Button{Text: "📝 Welcome 3", CallbackData: "adm_menu_edit_wel3"}, Button{Text: "📝 Welcome 4", CallbackData: "adm_menu_edit_wel4"}),
		row(Button{Text: "📖 Edit How-to-Use", CallbackData: "adm_menu_edit_how"}, Button{Text: "🆘 Edit Report Text", CallbackData: "adm_menu_edit_report"}),
		row(Button{Text: "💵 Activation Fee", CallbackData: "adm_menu_change_active_fee"}, Button{Text: "🛒 Buy Button Text", CallbackData: "adm_menu_edit_buy_btn"}),
		row(Button{Text: "🔙 Back Button Text", CallbackData: "adm_menu_edit_back_btn"}, Button{Text: "🎨 Premium Emojis", CallbackData: "adm_menu_member_emojis"}),
		row(Button{Text: "📡 Proof Channel", CallbackData: "adm_menu_set_proof_channel"}, Button{Text: "📢 Log Channel", CallbackData: "adm_menu_set_channel"}),
		row(Button{Text: "👥 List Admins", CallbackData: "adm_menu_list_admins"}, Button{Text: "➕ Add Admin", CallbackData: "adm_menu_add_admin"}),
		row(Button{Text: "➖ Remove Admin", CallbackData: "adm_menu_remove_admin"}, Button{Text: "🔑 Generate License Key", CallbackData: "adm_menu_gen_key"}),
	)
}
func ownerKeyboard() *Markup {
	return &Markup{Keyboard: [][]string{{"📊 Dashboard Stats", "📋 Manage Plans"}, {"➕ Add Plan", "📣 Broadcast"}, {"👑 Owner Access / Panel", "❌ Close Panel"}}, ResizeKeyboard: true}
}
func dashboardText(u *User) string {
	name := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if name == "" {
		name = "Owner"
	}
	return fmt.Sprintf("╔════════════════════╗\n       👑 <b>OWNER CONTROL CENTER</b>\n╚════════════════════╝\n\n👤 <b>Owner:</b> <a href='tg://user?id=%d'>%s</a>\n🟢 <b>System Status:</b> Online\n🔐 <b>Access Level:</b> Authorized Admin\n\n━━━━━━━━━━━━━━━━━━━━\n⚡ <i>Manage your store, user payments, automated toggles & settings.</i>", u.ID, esc(name))
}
func start(m *Message) {
	register(m.From)
	demos, _ := db.Query(`SELECT file_id,media_type FROM demo_videos ORDER BY id LIMIT 5`)
	if demos != nil {
		var items []struct{ FileID, Type string }
		for demos.Next() {
			var id, typ string
			if demos.Scan(&id, &typ) == nil && id != "" {
				items = append(items, struct{ FileID, Type string }{id, typ})
			}
		}
		demos.Close()
		if len(items) >= 2 {
			if err := tg.sendMediaGroup(m.Chat.ID, items); err != nil {
				// Fallback: if Telegram rejects the album, still deliver the demos.
				for _, it := range items {
					_ = tg.sendByMedia(m.Chat.ID, it.FileID, it.Type)
				}
			}
		} else if len(items) == 1 {
			_ = tg.sendByMedia(m.Chat.ID, items[0].FileID, items[0].Type)
		}
	}
	for i := 1; i <= 4; i++ {
		t := welcome(i)
		if t != "" && t != "DISABLED" {
			_, _ = tg.sendMessage(m.Chat.ID, t, nil)
		}
	}
	buy := emojiHTML("buy", "🛍️")
	welcome := emojiHTML("welcome", "👋")
	text := fmt.Sprintf("%s <b>Welcome back, %s!</b>\n\n%s <b>Select an exclusive plan below:</b>", welcome, esc(m.From.FirstName), buy)
	var rows [][]Button
	for _, p := range products() {
		rows = append(rows, row(Button{Text: fmt.Sprintf("%s %s — ₹%d", buy, p.Title, p.Price), CallbackData: "plan_sel_" + p.ID}))
	}
	r := []Button{{Text: "📖 How to Use", CallbackData: "btn_how_to_use"}}
	if setting("report_btn_status", "ON") == "ON" {
		r = append(r, Button{Text: "🚨 Report Issue", CallbackData: "btn_report_issue"})
	}
	rows = append(rows, r)
	_, _ = tg.sendMessage(m.Chat.ID, text, &Markup{InlineKeyboard: rows})
}
func welcome(i int) string {
	defaults := map[int]string{1: "🌟 <b>Welcome to VIP Access Store!</b>", 2: "✨ <i>Unlock exclusive premium content instantly.</i>", 3: "💎 <i>Affordable plans starting at just ₹98 only!</i>", 4: "👇 <i>Check out our demo media below and choose your favorite plan:</i>"}
	return setting(fmt.Sprintf("welcome_msg_%d", i), defaults[i])
}
func logChannel(text string) {
	if ch := setting("log_channel", ""); ch != "" {
		sendChatTarget(ch, text)
	}
}
func sendChatTarget(target, text string) {
	id, e := strconv.ParseInt(strings.TrimSpace(target), 10, 64)
	if e == nil {
		_, _ = tg.sendMessage(id, text, nil)
		return
	}
	if strings.HasPrefix(target, "@") {
		_, _ = tg.call("sendMessage", map[string]any{"chat_id": target, "text": text, "parse_mode": "HTML"})
	}
}

func planSelect(c *Callback) {
	pid := strings.TrimPrefix(c.Data, "plan_sel_")
	t, p, _, ok := product(pid)
	if !ok {
		_, _ = tg.sendMessage(c.Message.Chat.ID, "❌ This plan is no longer available.", nil)
		return
	}

	// Show the plan's preview media first. Multiple items are sent as one
	// Telegram album so the QR/payment prompt appears only after the previews.
	rows, err := db.Query(`SELECT file_id,media_type FROM product_videos WHERE product_id=? ORDER BY id LIMIT 10`, pid)
	if err == nil {
		var items []struct{ FileID, Type string }
		for rows.Next() {
			var id, typ string
			if rows.Scan(&id, &typ) == nil && id != "" {
				items = append(items, struct{ FileID, Type string }{id, typ})
			}
		}
		rows.Close()

		if len(items) >= 2 {
			if err := tg.sendMediaGroup(c.Message.Chat.ID, items); err != nil {
				for _, it := range items {
					_ = tg.sendByMedia(c.Message.Chat.ID, it.FileID, it.Type)
				}
			}
		} else if len(items) == 1 {
			_ = tg.sendByMedia(c.Message.Chat.ID, items[0].FileID, items[0].Type)
		}
	}

	// Do not open payment immediately. Show the confirmation step first.
	buyText := setting("buy_btn_text", "🛒 Buy Now")
	_, _ = tg.sendMessage(c.Message.Chat.ID,
		fmt.Sprintf("📦 <b>%s</b>\n\n💰 <b>Price:</b> ₹%d\n\n👇 Confirm your purchase:", esc(t), p),
		&Markup{InlineKeyboard: [][]Button{
			{{Text: buyText, CallbackData: "buy_" + pid}},
			{{Text: "❌ Cancel", CallbackData: "pay_cancel"}},
		}})
}

func paymentPrompt(chat, user int64, pid, title string, amount int64) {
	sess := Session{Stage: "awaiting_payment", ProductID: pid, Amount: amount}
	stateMu.Lock()
	userSessions[user] = sess
	stateMu.Unlock()
	_, _ = db.Exec(`INSERT OR REPLACE INTO payment_sessions(user_id,stage,product_id,amount,updated_at) VALUES(?,?,?,?,CURRENT_TIMESTAMP)`, user, sess.Stage, sess.ProductID, sess.Amount)
	var max sql.NullInt64
	_ = db.QueryRow(`SELECT MAX(order_id) FROM orders`).Scan(&max)
	next := int64(441)
	if max.Valid {
		next = max.Int64 + 1
	}
	upi := setting("active_upi", defaultUPI)
	note := fmt.Sprintf("Order_%s_%d", pid, user)
	u := "upi://pay?pa=" + url.QueryEscape(upi) + "&pn=" + url.QueryEscape(payeeName) + "&am=" + strconv.FormatInt(amount, 10) + "&cu=INR&tn=" + url.QueryEscape(note)
	qr, _ := qrcode.Encode(u, qrcode.Medium, 512)
	cap := fmt.Sprintf("%s <b>Secure Payment Gateway</b>\n\n📦 <b>Plan:</b> %s\n💰 <b>Total Payable: ₹%d</b>\n\n📱 <b>UPI ID:</b> <code>%s</code>\n👤 <b>Merchant:</b> %s\n\n1️⃣ <i>Transfer exactly ₹%d using any UPI app.</i>\n2️⃣ <i>After payment, click below and send your screenshot or 12-digit UTR.</i>\n\n🆔 <b>Order Reference:</b> #%d", emojiHTML("payment", "💳"), esc(title), amount, esc(upi), esc(payeeName), amount, next)
	_, _ = tg.sendPhoto(chat, qr, cap, &Markup{InlineKeyboard: [][]Button{{{Text: "✅ I Have Paid", CallbackData: "paid_confirm_" + pid}}, {{Text: "❌ Cancel Order", CallbackData: "pay_cancel"}}}})
}

func handleCallback(c *Callback) {
	markActive(c.From.ID)
	if c.Message == nil {
		return
	}
	d := c.Data
	switch {
	case d == "open_reply_dashboard":
		tg.answerCallback(c.ID, "Reply keyboard activated!", false)
		if admin(c.From.ID) {
			_, _ = tg.sendMessage(c.Message.Chat.ID, "⌨️ <b>Owner Access Keyboard Activated:</b>", ownerKeyboard())
		}
	case strings.HasPrefix(d, "plan_sel_"):
		tg.answerCallback(c.ID, "", false)
		planSelect(c)
	case d == "btn_back_to_store":
		tg.answerCallback(c.ID, "", false)
		tg.deleteMessage(c.Message.Chat.ID, c.Message.MessageID)
		start(c.Message)
	case d == "btn_how_to_use":
		tg.answerCallback(c.ID, setting("how_to_use_text", howToUseDefault), true)
	case d == "btn_report_issue":
		report(c)
	case strings.HasPrefix(d, "buy_"):
		tg.answerCallback(c.ID, "", false)
		pid := strings.TrimPrefix(d, "buy_")
		if t, p, _, ok := product(pid); ok {
			paymentPrompt(c.Message.Chat.ID, c.From.ID, pid, t, p)
		} else {
			_, _ = tg.sendMessage(c.Message.Chat.ID, "❌ This plan is no longer available.", nil)
		}
	case strings.HasPrefix(d, "pay_act_"):
		tg.answerCallback(c.ID, "", false)
		pid := strings.TrimPrefix(d, "pay_act_")
		paymentPrompt(c.Message.Chat.ID, c.From.ID, "ACT_"+pid, "Activation Fee for "+pid, activationFee())
	case strings.HasPrefix(d, "paid_confirm_"):
		tg.answerCallback(c.ID, "Awesome!", false)
		pid := strings.TrimPrefix(d, "paid_confirm_")
		// Preserve the exact plan amount already stored by paymentPrompt.
		sess, ok := loadSession(c.From.ID)
		if !ok || sess.ProductID != pid || sess.Amount < 0 {
			tg.answerCallback(c.ID, "Payment session expired. Please start again.", true)
			return
		}
		sess.Stage = "awaiting_proof"
		sess.ProductID = pid
		stateMu.Lock()
		userSessions[c.From.ID] = sess
		stateMu.Unlock()
		_, _ = db.Exec(`UPDATE payment_sessions SET stage=?,product_id=?,amount=?,updated_at=CURRENT_TIMESTAMP WHERE user_id=?`, sess.Stage, sess.ProductID, sess.Amount, c.From.ID)
		_, _ = tg.sendMessage(c.Message.Chat.ID, fmt.Sprintf("%s <b>Upload Payment Proof</b>\n\n<i>Please send your payment screenshot OR type your exact 12-digit UTR / Transaction ID below.</i>\n\n⚠️ <i>Text submissions require a correct 12-digit UTR format.</i>", emojiHTML("proof", "📸")), &Markup{InlineKeyboard: [][]Button{{{Text: "❌ Cancel", CallbackData: "pay_cancel"}}}})
	case d == "pay_cancel":
		tg.answerCallback(c.ID, "Cancelled", false)
		stateMu.Lock()
		delete(userSessions, c.From.ID)
		stateMu.Unlock()
		tg.deleteMessage(c.Message.Chat.ID, c.Message.MessageID)
		clearSession(c.From.ID)
		_, _ = tg.sendMessage(c.Message.Chat.ID, "❌ Payment cancelled.", nil)
		start(&Message{Chat: c.Message.Chat, From: c.From})
	case d == "premium_emoji_help":
		tg.answerCallback(c.ID, "", false)
		if admin(c.From.ID) {
			_, _ = tg.sendMessage(c.Message.Chat.ID, "✨ <b>Premium Emoji Setup</b>\n\nSend a Telegram Premium/custom emoji. The bot reads its <code>custom_emoji_id</code> from the message entity and saves it.", nil)
		}
	case strings.HasPrefix(d, "memberemoji_"):
		memberEmojiCB(c)
	case strings.HasPrefix(d, "toggle_"):
		toggle(c)
	case d == "adm_menu_stats":
		tg.answerCallback(c.ID, "Stats refreshed", false)
		if admin(c.From.ID) {
			_, _ = tg.sendMessage(c.Message.Chat.ID, statsText(), adminMarkup())
		}
	case strings.HasPrefix(d, "adm_menu_"):
		adminMenu(c)
	case strings.HasPrefix(d, "setprice_"):
		tg.answerCallback(c.ID, "", false)
		stateMu.Lock()
		adminStates[c.From.ID] = State{Step: "awaiting_new_price", ProductID: strings.TrimPrefix(d, "setprice_")}
		stateMu.Unlock()
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Enter new price:", nil)
	case strings.HasPrefix(d, "editlink_"):
		tg.answerCallback(c.ID, "", false)
		stateMu.Lock()
		adminStates[c.From.ID] = State{Step: "awaiting_new_link", ProductID: strings.TrimPrefix(d, "editlink_")}
		stateMu.Unlock()
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Enter new delivery link:", nil)
	case strings.HasPrefix(d, "delprod_"):
		deleteProduct(c, strings.TrimPrefix(d, "delprod_"))
	case strings.HasPrefix(d, "deldemo_"):
		deleteDemo(c, strings.TrimPrefix(d, "deldemo_"))
	case strings.HasPrefix(d, "order_"):
		orderAction(c)
	}
}

const howToUseDefault = "📖 <b>How to Buy & Use Guide:</b>\n\n1. Select your desired plan from the store menu.\n2. Pay the exact amount via QR or UPI ID.\n3. Click <b>'✅ I Have Paid'</b> and upload your payment screenshot or exact 12-digit UTR.\n4. Once verified, your secure delivery link will be unlocked instantly!"

func report(c *Callback) {
	tg.answerCallback(c.ID, "", false)
	if setting("report_btn_status", "ON") == "OFF" {
		return
	}
	h := strings.TrimPrefix(setting("owner_handle", defaultOwner), "@")
	_, _ = tg.sendMessage(c.Message.Chat.ID, setting("report_text", "🚨 <b>Customer Support & Report:</b>\n\n<i>Facing any payment or access issues? Click the button below to chat directly with the support owner.</i>"), &Markup{InlineKeyboard: [][]Button{{{Text: "💬 Chat with Support Owner", URL: "https://t.me/" + h}}}})
}
func activationFee() int64 {
	v, _ := strconv.ParseInt(setting("activation_fee", "499"), 10, 64)
	if v <= 0 {
		return 499
	}
	return v
}
func statsText() string {
	var total, today, keys, sales, rev, todayRev int64
	_ = db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&total)
	_ = db.QueryRow(`SELECT COUNT(*) FROM users WHERE DATE(joined_at)=DATE('now')`).Scan(&today)
	_ = db.QueryRow(`SELECT COUNT(*) FROM license_keys`).Scan(&keys)
	_ = db.QueryRow(`SELECT COUNT(*) FROM orders WHERE status='APPROVED'`).Scan(&sales)
	_ = db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM orders WHERE status='APPROVED'`).Scan(&rev)
	_ = db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM orders WHERE status='APPROVED' AND DATE(created_at)=DATE('now')`).Scan(&todayRev)
	return fmt.Sprintf("📊 <b>LIVE STORE STATS</b>\n\n👥 <b>Total Users:</b> %d\n🟢 <b>Active (last 30 sec):</b> %d\n🔥 <b>Peak Active:</b> %d\n🆕 <b>Today's Users:</b> %d\n\n🔑 <b>Total Keys:</b> %d\n📦 <b>Completed Sales:</b> %d\n💰 <b>Total Revenue:</b> ₹%d\n📈 <b>Today's Revenue:</b> ₹%d\n\n💳 <b>Active UPI:</b> %s\n⚡ <b>1st Auto-Approve:</b> %s\n⚡ <b>2nd Auto-Approve:</b> %s\n🔄 <b>2nd Payment Step:</b> %s", total, activeCount(), peakActive, today, keys, sales, rev, todayRev, esc(setting("active_upi", defaultUPI)), setting("auto_approve_1", "OFF"), setting("auto_approve_2", "OFF"), setting("enable_2nd_pay", "ON"))
}

func adminMenu(c *Callback) {
	if !admin(c.From.ID) {
		tg.answerCallback(c.ID, "Not authorized", true)
		return
	}
	tg.answerCallback(c.ID, "", false)
	act := strings.TrimPrefix(c.Data, "adm_menu_")
	switch {
	case act == "main":
		_, _ = tg.sendMessage(c.Message.Chat.ID, dashboardText(&c.From), adminMarkup())
	case act == "member_emojis":
		emojiManager(c.Message.Chat.ID)
	case act == "logs":
		recentOrders(c.Message.Chat.ID)
	case act == "list":
		listPlans(c.Message.Chat.ID)
	case act == "add_prod":
		setState(c.From.ID, State{Step: "prod_title"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Enter plan title:", nil)
	case act == "edit_single_prod":
		setState(c.From.ID, State{Step: "awaiting_single_prod_select"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send Plan ID to edit:\n\n"+planListPlain(), nil)
	case act == "price":
		var rows [][]Button
		for _, p := range products() {
			rows = append(rows, row(Button{Text: fmt.Sprintf("%s (₹%d)", p.Title, p.Price), CallbackData: "setprice_" + p.ID}))
		}
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Select plan to change price:", &Markup{InlineKeyboard: rows})
	case act == "edit_link":
		var rows [][]Button
		for _, p := range products() {
			rows = append(rows, row(Button{Text: p.Title, CallbackData: "editlink_" + p.ID}))
		}
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Select plan:", &Markup{InlineKeyboard: rows})
	case act == "del_prod":
		var rows [][]Button
		for _, p := range products() {
			rows = append(rows, row(Button{Text: "Delete: " + p.Title, CallbackData: "delprod_" + p.ID}))
		}
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Select plan to delete:", &Markup{InlineKeyboard: rows})
	case act == "remove_all_prod":
		_, _ = db.Exec(`DELETE FROM products; DELETE FROM product_videos`)
		_, _ = tg.sendMessage(c.Message.Chat.ID, "🗑️ All plans removed.", adminMarkup())
	case act == "set_owner":
		setState(c.From.ID, State{Step: "awaiting_owner_handle"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send new owner handle/ID:", nil)
	case act == "edit_buy_btn":
		setState(c.From.ID, State{Step: "awaiting_buy_btn_text"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send new Buy button text:", nil)
	case act == "edit_back_btn":
		setState(c.From.ID, State{Step: "awaiting_back_btn_text"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send new Back button text:", nil)
	case act == "toggle_report":
		v := setting("report_btn_status", "ON")
		if v == "ON" {
			v = "OFF"
		} else {
			v = "ON"
		}
		setSetting("report_btn_status", v)
		tg.editMarkup(c.Message.Chat.ID, c.Message.MessageID, adminMarkup())
	case strings.HasPrefix(act, "edit_wel"):
		setState(c.From.ID, State{Step: "awaiting_custom_welcome_" + strings.TrimPrefix(act, "edit_wel")})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send replacement text (DISABLED to bypass):", nil)
	case act == "edit_how":
		setState(c.From.ID, State{Step: "awaiting_how_to_use"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send replacement How-to-Use text:", nil)
	case act == "edit_report":
		setState(c.From.ID, State{Step: "awaiting_report_text"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send replacement support text:", nil)
	case act == "change_active_fee":
		setState(c.From.ID, State{Step: "awaiting_act_fee_val"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, fmt.Sprintf("Current fee ₹%d. Send new fee:", activationFee()), nil)
	case act == "broadcast":
		setState(c.From.ID, State{Step: "awaiting_broadcast"})
		broadcastMu.Lock()
		broadcastStop = false
		broadcastMu.Unlock()
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send message/photo/video to broadcast:", nil)
	case act == "change_upi":
		setState(c.From.ID, State{Step: "awaiting_new_upi"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send new UPI ID:", nil)
	case act == "set_proof_channel":
		setState(c.From.ID, State{Step: "awaiting_proof_channel"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send proof channel ID/@username:", nil)
	case act == "set_channel":
		setState(c.From.ID, State{Step: "awaiting_channel"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send log channel ID/@username:", nil)
	case act == "add_vid":
		setState(c.From.ID, State{Step: "awaiting_video"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Send/forward a photo or video:", nil)
	case act == "clear_vids":
		_, _ = db.Exec(`DELETE FROM demo_videos`)
		_, _ = tg.sendMessage(c.Message.Chat.ID, "🗑️ Global demo media cleared.", adminMarkup())
	case act == "add_admin":
		setState(c.From.ID, State{Step: "awaiting_add_admin"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Enter admin user ID:", nil)
	case act == "remove_admin":
		setState(c.From.ID, State{Step: "awaiting_remove_admin"})
		_, _ = tg.sendMessage(c.Message.Chat.ID, "Enter admin user ID to remove:", nil)
	case act == "list_admins":
		var s strings.Builder
		rows, e := db.Query(`SELECT user_id FROM admins ORDER BY user_id`)
		s.WriteString(fmt.Sprintf("👥 <b>Authorized Admins:</b>\n• <code>%d</code> (Root Owner)\n", superAdminID))
		if e == nil {
			for rows.Next() {
				var id int64
				_ = rows.Scan(&id)
				if id != superAdminID {
					s.WriteString(fmt.Sprintf("• <code>%d</code>\n", id))
				}
			}
			rows.Close()
		}
		_, _ = tg.sendMessage(c.Message.Chat.ID, s.String(), adminMarkup())
	case act == "gen_key":
		key := fmt.Sprintf("VIP-KEY-%08X-%04X", rand.Uint32(), rand.Uint32()&0xffff)
		_, _ = db.Exec(`INSERT INTO license_keys(license_key) VALUES(?)`, key)
		_, _ = tg.sendMessage(c.Message.Chat.ID, "🔑 <b>New License Key Generated!</b>\n\nKey: <code>"+key+"</code>", adminMarkup())
	case act == "setprice":
	}
}
func setState(id int64, s State) { stateMu.Lock(); adminStates[id] = s; stateMu.Unlock() }
func planListPlain() string {
	var b strings.Builder
	for _, p := range products() {
		b.WriteString(fmt.Sprintf("<code>%s</code> — %s (₹%d)\n", esc(p.ID), esc(p.Title), p.Price))
	}
	return b.String()
}
func listPlans(chat int64) {
	var b strings.Builder
	b.WriteString("📦 <b>Active Plans List:</b>\n\n")
	for _, p := range products() {
		b.WriteString(fmt.Sprintf("🆔 ID: <code>%s</code>\n✨ Title: %s\n💰 Price: ₹%d\n-------------------\n", esc(p.ID), esc(p.Title), p.Price))
	}
	_, _ = tg.sendMessage(chat, b.String(), adminMarkup())
}
func recentOrders(chat int64) {
	rows, e := db.Query(`SELECT order_id,user_id,amount,status,created_at FROM orders ORDER BY order_id DESC LIMIT 10`)
	if e != nil {
		return
	}
	defer rows.Close()
	var b strings.Builder
	b.WriteString("📜 <b>Recent Orders:</b>\n\n")
	for rows.Next() {
		var id, user, amount int64
		var status, at string
		_ = rows.Scan(&id, &user, &amount, &status, &at)
		b.WriteString(fmt.Sprintf("Order #%d | Status: %s\nUser: <code>%d</code> | ₹%d\nTime: %s\n---\n", id, status, user, amount, esc(at)))
	}
	_, _ = tg.sendMessage(chat, b.String(), adminMarkup())
}
func emojiManager(chat int64) {
	var rows [][]Button
	for k, v := range emojiCats {
		rows = append(rows, row(Button{Text: v[0], CallbackData: "memberemoji_" + k}))
	}
	rows = append(rows, row(Button{Text: "🔙 Back to Dashboard", CallbackData: "adm_menu_main"}))
	_, _ = tg.sendMessage(chat, "🎨 <b>MEMBER PREMIUM EMOJI MANAGER</b>\n\nSelect category and send Telegram Premium/custom emoji.", &Markup{InlineKeyboard: rows})
}
func memberEmojiCB(c *Callback) {
	if !admin(c.From.ID) {
		return
	}
	cat := strings.TrimPrefix(c.Data, "memberemoji_")
	if _, ok := emojiCats[cat]; !ok {
		return
	}
	setState(c.From.ID, State{Step: "awaiting_member_premium_emoji", Category: cat})
	_, _ = tg.sendMessage(c.Message.Chat.ID, fmt.Sprintf("%s\n\n📝 Used for: <i>%s</i>\n\n👇 Send a Telegram Premium/custom emoji.", emojiCats[cat][0], emojiCats[cat][1]), nil)
}
func toggle(c *Callback) {
	if !admin(c.From.ID) {
		return
	}
	k := map[string]string{"toggle_auto_app_1": "auto_approve_1", "toggle_auto_app_2": "auto_approve_2", "toggle_enable_2nd_pay": "enable_2nd_pay"}[c.Data]
	v := setting(k, "OFF")
	if v == "ON" {
		v = "OFF"
	} else {
		v = "ON"
	}
	setSetting(k, v)
	tg.answerCallback(c.ID, "Setting updated!", false)
	tg.editMarkup(c.Message.Chat.ID, c.Message.MessageID, adminMarkup())
}
func deleteProduct(c *Callback, id string) {
	if !admin(c.From.ID) {
		return
	}
	_, _ = db.Exec(`DELETE FROM products WHERE product_id=?`, id)
	_, _ = db.Exec(`DELETE FROM product_videos WHERE product_id=?`, id)
	tg.answerCallback(c.ID, "Deleted", false)
	_, _ = tg.sendMessage(c.Message.Chat.ID, "🗑️ Plan <code>"+esc(id)+"</code> deleted.", adminMarkup())
}
func deleteDemo(c *Callback, id string) {
	if !admin(c.From.ID) {
		return
	}
	_, _ = db.Exec(`DELETE FROM demo_videos WHERE id=?`, id)
	tg.answerCallback(c.ID, "Deleted", false)
	_, _ = tg.sendMessage(c.Message.Chat.ID, "🗑️ Demo media deleted.", adminMarkup())
}

func handleMessage(m *Message) {
	if m == nil || m.From == nil {
		return
	}
	markActive(m.From.ID)
	register(m.From)
	if m.Text == "/start" || m.Text == "/store" {
		clearSession(m.From.ID)
		start(m)
		return
	}
	if m.Text == "/admin" {
		if admin(m.From.ID) {
			_, _ = tg.sendMessage(m.Chat.ID, dashboardText(m.From), adminMarkup())
			_, _ = tg.sendMessage(m.Chat.ID, "⌨️ <b>Owner Access Keyboard Enabled:</b>", ownerKeyboard())
		}
		return
	}
	if m.Text == "/stats" {
		if m.From.ID == superAdminID {
			_, _ = tg.sendMessage(m.Chat.ID, statsText(), nil)
		}
		return
	}
	if admin(m.From.ID) {
		if handleOwnerKeyboard(m) {
			return
		}
	}
	stateMu.RLock()
	s, hasState := adminStates[m.From.ID]
	sess, hasSess := userSessions[m.From.ID]
	stateMu.RUnlock()
	if !hasSess {
		if loaded, ok := loadSession(m.From.ID); ok {
			sess, hasSess = loaded, true
			stateMu.Lock()
			userSessions[m.From.ID] = loaded
			stateMu.Unlock()
		}
	}
	if hasState && admin(m.From.ID) {
		if handleAdminState(m, s) {
			return
		}
	}
	if hasSess && sess.Stage == "awaiting_proof" {
		handleProof(m, sess)
		return
	}
}
func handleOwnerKeyboard(m *Message) bool {
	switch m.Text {
	case "📊 Dashboard Stats":
		_, _ = tg.sendMessage(m.Chat.ID, statsText(), nil)
		return true
	case "📋 Manage Plans":
		listPlans(m.Chat.ID)
		return true
	case "➕ Add Plan":
		setState(m.From.ID, State{Step: "prod_title"})
		_, _ = tg.sendMessage(m.Chat.ID, "Enter plan title:", nil)
		return true
	case "📣 Broadcast":
		setState(m.From.ID, State{Step: "awaiting_broadcast"})
		_, _ = tg.sendMessage(m.Chat.ID, "Send message/photo/video to broadcast:", nil)
		return true
	case "👑 Owner Access / Panel":
		_, _ = tg.sendMessage(m.Chat.ID, dashboardText(m.From), adminMarkup())
		return true
	case "❌ Close Panel":
		_, _ = tg.sendMessage(m.Chat.ID, "⌨️ Owner keyboard closed.", &Markup{RemoveKeyboard: true})
		return true
	}
	return false
}
func handleAdminState(m *Message, s State) bool {
	v := strings.TrimSpace(m.Text)
	switch s.Step {
	case "awaiting_member_premium_emoji":
		ok, id := saveEmoji(s.Category, m)
		if !ok {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ Premium/custom emoji detect nahi hua. Actual Telegram custom emoji send karo.", nil)
			return true
		}
		setState(m.From.ID, State{})
		stateMu.Lock()
		delete(adminStates, m.From.ID)
		stateMu.Unlock()
		_, _ = tg.sendMessage(m.Chat.ID, fmt.Sprintf("✅ <b>%s</b> premium emoji saved!\n\n🆔 Custom Emoji ID: <code>%s</code>", emojiCats[s.Category][0], esc(id)), adminMarkup())
		return true
	case "prod_title":
		setState(m.From.ID, State{Step: "prod_price", Title: v})
		_, _ = tg.sendMessage(m.Chat.ID, "Enter plan price (numbers only):", nil)
		return true
	case "prod_price":
		p, e := strconv.ParseInt(v, 10, 64)
		if e != nil || p <= 0 {
			_, _ = tg.sendMessage(m.Chat.ID, "Price must be greater than 0.", nil)
			return true
		}
		s.Price = p
		s.Step = "prod_link"
		setState(m.From.ID, s)
		_, _ = tg.sendMessage(m.Chat.ID, "Enter delivery link:", nil)
		return true
	case "prod_link":
		s.Link = v
		if s.Title == "" || s.Price <= 0 {
			return true
		}
		var id string
		for {
			id = fmt.Sprintf("pkg_%06x", rand.Intn(0xffffff))
			var exists int
			_ = db.QueryRow(`SELECT COUNT(*) FROM products WHERE product_id=?`, id).Scan(&exists)
			if exists == 0 {
				break
			}
		}
		if _, e := db.Exec(`INSERT INTO products(product_id,title,price,delivery_link) VALUES(?,?,?,?)`, id, s.Title, s.Price, s.Link); e != nil {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ Could not create plan. Try again.", nil)
			return true
		}
		s.Step = "prod_medias_collection"
		s.ProductID = id
		s.MediaCount = 0
		setState(m.From.ID, s)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Plan created. Send up to 5 photos/videos, then /done.", nil)
		return true
	case "prod_medias_collection":
		if strings.EqualFold(v, "/done") {
			stateMu.Lock()
			delete(adminStates, m.From.ID)
			stateMu.Unlock()
			_, _ = tg.sendMessage(m.Chat.ID, fmt.Sprintf("🎉 Plan setup complete with %d media items!", s.MediaCount), adminMarkup())
			return true
		}
		if addMediaToProduct(s.ProductID, m) {
			s.MediaCount++
			if s.MediaCount >= 5 {
				stateMu.Lock()
				delete(adminStates, m.From.ID)
				stateMu.Unlock()
				_, _ = tg.sendMessage(m.Chat.ID, "✅ 5 media added. Setup complete.", adminMarkup())
			} else {
				setState(m.From.ID, s)
				_, _ = tg.sendMessage(m.Chat.ID, fmt.Sprintf("✅ Media #%d added! Send more or /done.", s.MediaCount), nil)
			}
			return true
		}
		_, _ = tg.sendMessage(m.Chat.ID, "❌ Send a valid photo/video or /done.", nil)
		return true
	case "awaiting_single_prod_select":
		if _, _, _, ok := product(v); !ok {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ Invalid Plan ID.", nil)
			return true
		}
		s.ProductID = v
		s.Step = "awaiting_single_prod_title"
		setState(m.From.ID, s)
		_, _ = tg.sendMessage(m.Chat.ID, "Send new title or 'skip':", nil)
		return true
	case "awaiting_single_prod_title":
		if !strings.EqualFold(v, "skip") {
			_, _ = db.Exec(`UPDATE products SET title=? WHERE product_id=?`, v, s.ProductID)
		}
		s.Step = "awaiting_single_prod_price"
		setState(m.From.ID, s)
		_, _ = tg.sendMessage(m.Chat.ID, "Send new price or 'skip':", nil)
		return true
	case "awaiting_single_prod_price":
		if !strings.EqualFold(v, "skip") {
			p, e := strconv.ParseInt(v, 10, 64)
			if e != nil || p <= 0 {
				_, _ = tg.sendMessage(m.Chat.ID, "Price must be greater than 0.", nil)
				return true
			}
			_, _ = db.Exec(`UPDATE products SET price=? WHERE product_id=?`, p, s.ProductID)
		}
		s.Step = "awaiting_single_prod_link"
		setState(m.From.ID, s)
		_, _ = tg.sendMessage(m.Chat.ID, "Send new delivery link or 'skip':", nil)
		return true
	case "awaiting_single_prod_link":
		if !strings.EqualFold(v, "skip") {
			_, _ = db.Exec(`UPDATE products SET delivery_link=? WHERE product_id=?`, v, s.ProductID)
		}
		stateMu.Lock()
		delete(adminStates, m.From.ID)
		stateMu.Unlock()
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Plan updated.", adminMarkup())
		return true
	case "awaiting_new_price":
		p, e := strconv.ParseInt(v, 10, 64)
		if e != nil || p <= 0 {
			_, _ = tg.sendMessage(m.Chat.ID, "Price must be greater than 0.", nil)
			return true
		}
		_, _ = db.Exec(`UPDATE products SET price=? WHERE product_id=?`, p, s.ProductID)
		stateMu.Lock()
		delete(adminStates, m.From.ID)
		stateMu.Unlock()
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Price updated.", adminMarkup())
		return true
	case "awaiting_new_link":
		_, _ = db.Exec(`UPDATE products SET delivery_link=? WHERE product_id=?`, v, s.ProductID)
		stateMu.Lock()
		delete(adminStates, m.From.ID)
		stateMu.Unlock()
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Delivery link updated.", adminMarkup())
		return true
	case "awaiting_owner_handle":
		setSetting("owner_handle", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Owner handle updated.", adminMarkup())
		return true
	case "awaiting_buy_btn_text":
		setSetting("buy_btn_text", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Buy button text updated.", adminMarkup())
		return true
	case "awaiting_back_btn_text":
		setSetting("back_btn_text", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Back button text updated.", adminMarkup())
		return true
	case "awaiting_custom_welcome_1", "awaiting_custom_welcome_2", "awaiting_custom_welcome_3", "awaiting_custom_welcome_4":
		idx := strings.TrimPrefix(s.Step, "awaiting_custom_welcome_")
		setSetting("welcome_msg_"+idx, v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Welcome message updated.", adminMarkup())
		return true
	case "awaiting_how_to_use":
		setSetting("how_to_use_text", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ How-to-Use updated.", adminMarkup())
		return true
	case "awaiting_report_text":
		setSetting("report_text", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Report text updated.", adminMarkup())
		return true
	case "awaiting_act_fee_val":
		p, e := strconv.ParseInt(v, 10, 64)
		if e != nil || p <= 0 {
			_, _ = tg.sendMessage(m.Chat.ID, "Fee must be greater than 0.", nil)
			return true
		}
		setSetting("activation_fee", strconv.FormatInt(p, 10))
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Activation fee updated.", adminMarkup())
		return true
	case "awaiting_new_upi":
		setSetting("active_upi", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ UPI updated.", adminMarkup())
		return true
	case "awaiting_proof_channel":
		setSetting("proof_channel", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Proof channel updated.", adminMarkup())
		return true
	case "awaiting_channel":
		setSetting("log_channel", v)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Log channel updated.", adminMarkup())
		return true
	case "awaiting_add_admin":
		id, e := strconv.ParseInt(v, 10, 64)
		if e != nil {
			_, _ = tg.sendMessage(m.Chat.ID, "Invalid user ID.", nil)
			return true
		}
		_, _ = db.Exec(`INSERT OR IGNORE INTO admins(user_id) VALUES(?)`, id)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Admin added.", adminMarkup())
		return true
	case "awaiting_remove_admin":
		id, e := strconv.ParseInt(v, 10, 64)
		if e != nil {
			_, _ = tg.sendMessage(m.Chat.ID, "Invalid user ID.", nil)
			return true
		}
		if id == superAdminID {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ Root owner cannot be removed.", nil)
			return true
		}
		_, _ = db.Exec(`DELETE FROM admins WHERE user_id=?`, id)
		clearState(m.From.ID)
		_, _ = tg.sendMessage(m.Chat.ID, "✅ Admin removed.", adminMarkup())
		return true
	case "awaiting_video":
		if addDemoMedia(m) {
			clearState(m.From.ID)
			_, _ = tg.sendMessage(m.Chat.ID, "✅ Demo media added.", adminMarkup())
		} else {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ Send photo/video.", nil)
		}
		return true
	case "awaiting_broadcast":
		go broadcast(m)
		return true
	}
	return false
}
func clearState(id int64) { stateMu.Lock(); delete(adminStates, id); stateMu.Unlock() }
func addMediaToProduct(pid string, m *Message) bool {
	id, typ := mediaID(m)
	if id == "" {
		return false
	}
	_, e := db.Exec(`INSERT INTO product_videos(product_id,file_id,media_type) VALUES(?,?,?)`, pid, id, typ)
	return e == nil
}
func addDemoMedia(m *Message) bool {
	id, typ := mediaID(m)
	if id == "" {
		return false
	}
	_, e := db.Exec(`INSERT OR IGNORE INTO demo_videos(file_id,media_type) VALUES(?,?)`, id, typ)
	return e == nil
}
func mediaID(m *Message) (string, string) {
	if m.Video != nil {
		return m.Video.FileID, "video"
	}
	if len(m.Photo) > 0 {
		return m.Photo[len(m.Photo)-1].FileID, "photo"
	}
	return "", ""
}

func handleProof(m *Message, sess Session) {
	var note string
	photoID := ""
	if len(m.Photo) > 0 {
		photoID = m.Photo[len(m.Photo)-1].FileID
	} else {
		note = strings.TrimSpace(m.Text)
		if len(note) != 12 || !allDigits(note) {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ UTR must be exactly 12 digits. Send again or /start to cancel.", nil)
			return
		}
	}
	if note != "" || photoID != "" {
		var exists int
		_ = db.QueryRow(`SELECT COUNT(*) FROM orders WHERE screenshot_id=? AND screenshot_id<>''`, func() string {
			if note != "" {
				return note
			}
			return photoID
		}()).Scan(&exists)
		if exists > 0 {
			_, _ = tg.sendMessage(m.Chat.ID, "❌ This payment proof/UTR has already been submitted.", nil)
			return
		}
	}
	amount := sess.Amount
	if strings.HasPrefix(sess.ProductID, "ACT_") {
		amount = activationFee()
	}
	auto := setting("auto_approve_1", "OFF") == "ON"
	if strings.HasPrefix(sess.ProductID, "ACT_") {
		auto = setting("auto_approve_2", "OFF") == "ON"
	}
	status := "PENDING"
	if auto {
		status = "APPROVED"
	}
	res, e := db.Exec(`INSERT INTO orders(user_id,product_id,amount,status,screenshot_id) VALUES(?,?,?,?,?)`, m.From.ID, sess.ProductID, amount, status, func() string {
		if photoID != "" {
			return photoID
		}
		return note
	}())
	if e != nil {
		_, _ = tg.sendMessage(m.Chat.ID, "❌ Could not create order. Try again.", nil)
		return
	}
	oid, _ := res.LastInsertId()
	clearSession(m.From.ID)
	if auto {
		deliver(m.From.ID, sess.ProductID, oid, amount)
		return
	}
	_, _ = tg.sendMessage(m.Chat.ID, fmt.Sprintf("%s <b>Payment proof submitted!</b> Please wait while admin verifies order <b>#%d</b>.", emojiHTML("proof", "⏳"), oid), nil)
	cap := fmt.Sprintf("🔔 <b>New Payment Proof Received! (#ID %d)</b>\n\n👤 User: <code>%d</code> (@%s)\n📦 Plan: <code>%s</code>\n💰 Amount: <b>₹%d</b>\n📝 UTR / Note: <code>%s</code>", oid, m.From.ID, esc(orNone(m.From.Username)), esc(sess.ProductID), amount, esc(note))
	markup := &Markup{InlineKeyboard: [][]Button{{{Text: "✅ Approve", CallbackData: fmt.Sprintf("order_app_%d", oid)}, {Text: "❌ Reject", CallbackData: fmt.Sprintf("order_rej_%d", oid)}}}}
	target := setting("proof_channel", setting("log_channel", ""))
	if target != "" {
		sendProofTarget(target, photoID, cap, markup)
	}
	sendProofTarget(strconv.FormatInt(superAdminID, 10), photoID, cap, markup)
}
func allDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
func clearSession(id int64) {
	stateMu.Lock()
	delete(userSessions, id)
	stateMu.Unlock()
	_, _ = db.Exec(`DELETE FROM payment_sessions WHERE user_id=?`, id)
}
func loadSession(id int64) (Session, bool) {
	var s Session
	e := db.QueryRow(`SELECT stage,product_id,amount FROM payment_sessions WHERE user_id=?`, id).Scan(&s.Stage, &s.ProductID, &s.Amount)
	return s, e == nil
}
func sendProofTarget(target, photoID, cap string, markup *Markup) {
	id, e := strconv.ParseInt(strings.TrimSpace(target), 10, 64)
	if e == nil {
		if photoID != "" {
			_, _ = tg.call("sendPhoto", map[string]any{"chat_id": id, "photo": photoID, "caption": cap, "parse_mode": "HTML", "reply_markup": markup})
		} else {
			_, _ = tg.sendMessage(id, cap, markup)
		}
		return
	}
	if strings.HasPrefix(target, "@") {
		if photoID != "" {
			_, _ = tg.call("sendPhoto", map[string]any{"chat_id": target, "photo": photoID, "caption": cap, "parse_mode": "HTML", "reply_markup": markup})
		} else {
			_, _ = tg.call("sendMessage", map[string]any{"chat_id": target, "text": cap, "parse_mode": "HTML", "reply_markup": markup})
		}
	}
}

func orderAction(c *Callback) {
	if !admin(c.From.ID) {
		return
	}
	p := strings.Split(c.Data, "_")
	if len(p) != 3 {
		return
	}
	oid, _ := strconv.ParseInt(p[2], 10, 64)
	var uid int64
	var pid, status string
	var amount int64
	e := db.QueryRow(`SELECT user_id,product_id,amount,status FROM orders WHERE order_id=?`, oid).Scan(&uid, &pid, &amount, &status)
	if e != nil {
		tg.answerCallback(c.ID, "Order not found", true)
		return
	}
	if status != "PENDING" {
		tg.answerCallback(c.ID, "Order already "+status, true)
		return
	}
	if p[1] == "app" {
		r, e := db.Exec(`UPDATE orders SET status='APPROVED' WHERE order_id=? AND status='PENDING'`, oid)
		if e != nil {
			return
		}
		n, _ := r.RowsAffected()
		if n != 1 {
			tg.answerCallback(c.ID, "Order already processed", true)
			return
		}
		deliver(uid, pid, oid, amount)
		tg.answerCallback(c.ID, "Order approved", false)
		if c.Message.Caption != "" {
			tg.editCaption(c.Message.Chat.ID, c.Message.MessageID, c.Message.Caption+"\n\n✅ <b>Status: Approved</b>")
		} else {
			tg.editText(c.Message.Chat.ID, c.Message.MessageID, c.Message.Text+"\n\n✅ <b>Status: Approved</b>")
		}
		logChannel(fmt.Sprintf("✅ <b>Order #%d Approved</b> (User: %d, Amount: ₹%d)", oid, uid, amount))
		return
	}
	r, e := db.Exec(`UPDATE orders SET status='REJECTED' WHERE order_id=? AND status='PENDING'`, oid)
	if e != nil {
		return
	}
	n, _ := r.RowsAffected()
	if n != 1 {
		tg.answerCallback(c.ID, "Order already processed", true)
		return
	}
	_, _ = tg.sendMessage(uid, fmt.Sprintf("%s <b>Aapka Order #%d Reject ho gaya hai!</b>\n\n🔍 <i>Karan:</i> Valid UTR/payment proof verify nahi hua.\n\n🛍️ /start se dobara order place karein.", emojiHTML("error", "❌"), oid), nil)
	tg.answerCallback(c.ID, "Order rejected", false)
	if c.Message.Caption != "" {
		tg.editCaption(c.Message.Chat.ID, c.Message.MessageID, c.Message.Caption+"\n\n❌ <b>Status: Rejected</b>")
	} else {
		tg.editText(c.Message.Chat.ID, c.Message.MessageID, c.Message.Text+"\n\n❌ <b>Status: Rejected</b>")
	}
	logChannel(fmt.Sprintf("❌ <b>Order #%d Rejected</b>", oid))
}
func deliver(uid int64, pid string, oid, amount int64) {
	real := strings.TrimPrefix(pid, "ACT_")
	title, _, link, _ := product(real)
	owner := setting("owner_handle", defaultOwner)
	contact := "https://t.me/" + strings.TrimPrefix(owner, "@")
	if strings.HasPrefix(pid, "ACT_") || setting("enable_2nd_pay", "ON") == "OFF" {
		final := fmt.Sprintf("🎉 <b>Account Fully Activated! & Delivery Link Unlocked!</b> 🎉\n\n✅ <i>Your payment and verification are complete.</i>\n🔗 <b>Secure Delivery Link:</b> %s\n\n👤 <b>Support Owner:</b> %s", esc(link), esc(owner))
		_, _ = tg.sendMessage(uid, fmt.Sprintf("%s\n\n%s", emojiHTML("success", "🎉"), final), &Markup{InlineKeyboard: [][]Button{{{Text: "💬 Contact Owner", URL: contact}}}})
		return
	}
	template := setting("approve_msg_template", "✨ <b>Step 1 Verified Successfully!</b>\n\n📦 <b>Plan:</b> {plan_title}\n⚠️ <b>Final Step:</b> Pay an activation fee of <b>₹{active_fee}</b> to unlock your permanent secure delivery link.\n\n👇 <i>Click the button below to complete payment:</i>")
	template = strings.ReplaceAll(template, "{plan_title}", esc(title))
	template = strings.ReplaceAll(template, "{active_fee}", strconv.FormatInt(activationFee(), 10))
	_, _ = tg.sendMessage(uid, fmt.Sprintf("%s\n\n%s", emojiHTML("success", "✅"), template), &Markup{InlineKeyboard: [][]Button{{{Text: fmt.Sprintf("Pay Activation Fee (₹%d)", activationFee()), CallbackData: "pay_act_" + real}}}})
}

func broadcast(m *Message) {
	stateMu.Lock()
	delete(adminStates, m.From.ID)
	stateMu.Unlock()
	rows, e := db.Query(`SELECT user_id FROM users`)
	if e != nil {
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	broadcastMu.Lock()
	broadcastStop = false
	broadcastMu.Unlock()
	sent := 0
	for _, id := range ids {
		broadcastMu.Lock()
		stop := broadcastStop
		broadcastMu.Unlock()
		if stop {
			break
		}
		if m.Text != "" {
			if _, e := tg.sendMessage(id, m.Text, nil); e == nil {
				sent++
			}
		} else if m.Video != nil {
			if tg.sendVideo(id, m.Video.FileID, m.Caption, nil) == nil {
				sent++
			}
		} else if len(m.Photo) > 0 {
			if _, e := tg.call("sendPhoto", map[string]any{"chat_id": id, "photo": m.Photo[len(m.Photo)-1].FileID, "caption": m.Caption, "parse_mode": "HTML"}); e == nil {
				sent++
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	_, _ = tg.sendMessage(m.Chat.ID, fmt.Sprintf("📣 Broadcast finished. Sent: %d/%d", sent, len(ids)), adminMarkup())
}

func poll() {
	offset := 0
	for {
		r, e := tg.call("getUpdates", map[string]any{"offset": offset, "timeout": 50, "allowed_updates": []string{"message", "callback_query"}})
		if e != nil {
			log.Println(e)
			time.Sleep(2 * time.Second)
			continue
		}
		var us []Update
		if e = json.Unmarshal(r, &us); e != nil {
			log.Println(e)
			time.Sleep(time.Second)
			continue
		}
		for _, u := range us {
			offset = u.UpdateID + 1
			if u.Message != nil {
				go handleMessage(u.Message)
			} else if u.Callback != nil {
				go handleCallback(u.Callback)
			}
		}
	}
}
func main() {
	if botToken == "" || superAdminID == 0 {
		log.Fatal("Set BOT_TOKEN and SUPER_ADMIN_ID in environment")
	}
	tg.Token = botToken
	tg.Client = &http.Client{Timeout: 65 * time.Second}
	if e := initDB(); e != nil {
		log.Fatal(e)
	}
	log.Println("VIP Store Bot (Go) online")
	poll()
}
