package domain

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// IsInformaticsURL — ссылка ведёт на informatics (основной домен или зеркало).
func IsInformaticsURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return isInformaticsHost(u.Hostname())
}

// informaticsHosts — все хосты informatics (основной и старое зеркало mccme).
func isInformaticsHost(host string) bool {
	switch strings.ToLower(host) {
	case "informatics.msk.ru", "www.informatics.msk.ru",
		"informatics.mccme.ru", "www.informatics.mccme.ru":
		return true
	}
	return false
}

// RewriteInformaticsHost приводит informatics-URL к зеркалу из baseURL (обычно
// base_url кредов): подменяет хост и схему, чтобы любые вставленные ссылки
// (msk/mccme, www, http) вели на настроенный адрес. Не-informatics ссылки,
// пустой/битый baseURL не трогает.
func RewriteInformaticsHost(rawURL, baseURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return rawURL
	}
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || !isInformaticsHost(u.Hostname()) {
		return rawURL
	}
	u.Host = base.Host
	if base.Scheme != "" {
		u.Scheme = base.Scheme
	}
	return u.String()
}

// informaticsURLRe — ссылка на informatics в произвольном тексте (JSON, поля
// формы): схема + любой из хостов зеркала. Всё после хоста не трогаем.
var informaticsURLRe = regexp.MustCompile(`(?i)\bhttps?://(?:www\.)?informatics\.(?:msk\.ru|mccme\.ru)`)

// RewriteInformaticsHostsInText переписывает хост всех informatics-ссылок в
// произвольном тексте на хост из baseURL. Нужно там, где ссылки лежат не
// отдельным полем, а внутри JSON (provider_config, сырые файлы, бандл импорта).
// Пустой/битый baseURL или отсутствие informatics-ссылок — текст как есть.
func RewriteInformaticsHostsInText(text, baseURL string) string {
	base, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || base.Host == "" {
		return text
	}
	scheme := base.Scheme
	if scheme == "" {
		scheme = "https"
	}
	want := scheme + "://" + base.Host
	return informaticsURLRe.ReplaceAllLiteralString(text, want)
}

func NormalizeTaskURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	u, err := url.Parse(s)
	if err != nil {
		return s
	}

	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""

	// Зеркала informatics (informatics.mccme.ru — старый домен того же сайта)
	// канонизируем в informatics.msk.ru, иначе ссылки из контеста не совпадут
	// с URL, которые строятся из посылок, и плюсы не подсветятся. Канонизация
	// касается только сопоставления (normalized_url) — видимая ссылка в таблице
	// остаётся такой, какой её ввели.
	switch u.Host {
	case "informatics.mccme.ru", "www.informatics.mccme.ru", "www.informatics.msk.ru":
		u.Host = "informatics.msk.ru"
	}

	if canonical, ok := canonicalCodeforcesTaskURL(u); ok {
		return canonical
	}

	if canonical, ok := canonicalACMPTaskURL(u); ok {
		return canonical
	}

	if canonical, ok := canonicalInformaticsTaskURL(u); ok {
		return canonical
	}

	if canonical, ok := canonicalEjudgeTaskURL(u); ok {
		return canonical
	}

	if u.Path != "/" {
		u.Path = strings.TrimRight(u.Path, "/")
		if u.Path == "" {
			u.Path = "/"
		}
	}

	return u.String()
}

// canonicalCodeforcesTaskURL приводит разные формы ссылок на задачу Codeforces
// к единому виду, чтобы ссылки из data/contests.json совпадали с URL, которые
// строятся из сабмитов пользователя.
//
// Варианты ссылки на одну задачу:
//   - https://codeforces.com/edu/course/<course>/lesson/<lesson>/<step>/practice/contest/<id>/problem/<idx>
//   - https://codeforces.com/contest/<id>/problem/<idx>
//   - https://codeforces.com/problemset/problem/<id>/<idx>
//   - https://codeforces.com/gym/<id>/problem/<idx>
//
// канонизируются по числовому id: gym (id >= 100000) -> /gym/...,
// остальное -> /problemset/problem/...; индекс задачи приводится к верхнему
// регистру, query/fragment отбрасываются.
func canonicalCodeforcesTaskURL(u *url.URL) (string, bool) {
	host := strings.ToLower(u.Hostname())
	if host != "codeforces.com" && host != "www.codeforces.com" {
		return "", false
	}

	segments := splitPathSegments(u.Path)
	// Учебная практика содержит обычный путь contest/<id>/problem/<idx>
	// после префикса курса. Ссылка для перехода остаётся исходной.
	if len(segments) == 11 && segments[0] == "edu" && segments[1] == "course" &&
		segments[3] == "lesson" && segments[6] == "practice" && segments[7] == "contest" {
		segments = segments[7:]
	}
	if len(segments) < 4 {
		return "", false
	}

	var rawID, rawIndex string
	switch {
	case strings.EqualFold(segments[0], "contest") && strings.EqualFold(segments[2], "problem"):
		rawID, rawIndex = segments[1], segments[3]
	case strings.EqualFold(segments[0], "gym") && strings.EqualFold(segments[2], "problem"):
		rawID, rawIndex = segments[1], segments[3]
	case strings.EqualFold(segments[0], "problemset") && strings.EqualFold(segments[1], "problem"):
		rawID, rawIndex = segments[2], segments[3]
	default:
		return "", false
	}

	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return "", false
	}

	index := strings.ToUpper(strings.TrimSpace(rawIndex))
	if index == "" {
		return "", false
	}

	if id >= 100000 {
		return fmt.Sprintf("https://codeforces.com/gym/%d/problem/%s", id, index), true
	}
	return fmt.Sprintf("https://codeforces.com/problemset/problem/%d/%s", id, index), true
}

// canonicalACMPTaskURL приводит разные формы ссылок на задачу acmp.ru к единому
// виду по числовому id_task, чтобы ссылка из контеста совпадала с URL, которые
// строит клиент из решённых задач (он отдаёт "https://acmp.ru/?main=task&id_task=N").
// Отличаются обычно путь (/index.asp против /), порядок query, регистр main,
// схема (http/https) и префикс www — всё это к матчингу отношения не имеет.
// Канонизация касается только normalized_url; видимая ссылка остаётся исходной.
func canonicalACMPTaskURL(u *url.URL) (string, bool) {
	host := strings.ToLower(u.Hostname())
	if host != "acmp.ru" && host != "www.acmp.ru" {
		return "", false
	}

	rawID := strings.TrimSpace(u.Query().Get("id_task"))
	if rawID == "" {
		return "", false
	}
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return "", false
	}

	return fmt.Sprintf("https://acmp.ru/?main=task&id_task=%d", id), true
}

// canonicalInformaticsTaskURL приводит ссылки на задачу informatics к единому
// виду по chapterid. Задача на informatics адресуется chapterid (это же id
// задачи в посылках), а параметр id — это сборник/страница-контейнер, который у
// одной и той же задачи может отличаться (та же задача попадает в разные
// сборники/курсы). Ссылка из «браузерной» формы …view.php?id=2296&chapterid=2937
// иначе не совпала бы с посылками, которые строятся как …view.php?chapterid=2937.
// Ссылки-сборники (id без chapterid) не трогаем — это не задача, а страница
// контеста (её разворачивает билд в отдельные задачи).
func canonicalInformaticsTaskURL(u *url.URL) (string, bool) {
	host := strings.ToLower(u.Hostname())
	if host != "informatics.msk.ru" {
		return "", false
	}
	if !strings.EqualFold(strings.TrimSpace(u.Path), "/mod/statements/view.php") {
		return "", false
	}

	rawID := strings.TrimSpace(u.Query().Get("chapterid"))
	if rawID == "" {
		return "", false
	}
	id, err := strconv.Atoi(rawID)
	if err != nil || id <= 0 {
		return "", false
	}

	return fmt.Sprintf("https://informatics.msk.ru/mod/statements/view.php?chapterid=%d", id), true
}

// canonicalEjudgeTaskURL приводит ссылки на задачу/контест любого ejudge
// (new-client) к единому виду по contest_id (+ prob_id для конкретной задачи).
// Хост оставляем — он различает экземпляры ejudge; схему приводим к https,
// прочие параметры (SID, action, locale_id…) и фрагмент отбрасываем. Экземпляр
// ejudge узнаётся по форме URL (путь …/new-client + contest_id), а не по
// списку хостов, поэтому работает для любого сконфигурированного ejudge.
// Канонизация касается только сопоставления (normalized_url).
func canonicalEjudgeTaskURL(u *url.URL) (string, bool) {
	if !isEjudgeNewClientPath(u.Path) {
		return "", false
	}
	q := u.Query()
	contestID, err := strconv.Atoi(strings.TrimSpace(q.Get("contest_id")))
	if err != nil || contestID <= 0 {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}

	base := fmt.Sprintf("https://%s/new-client?contest_id=%d", host, contestID)
	if probID, err := strconv.Atoi(strings.TrimSpace(q.Get("prob_id"))); err == nil && probID > 0 {
		base += fmt.Sprintf("&prob_id=%d", probID)
	}
	return base, true
}

// isEjudgeNewClientPath распознаёт путь клиента ejudge: сам "/new-client" или
// оканчивающийся на него (например "/cgi-bin/new-client").
func isEjudgeNewClientPath(path string) bool {
	path = strings.ToLower(strings.TrimRight(strings.TrimSpace(path), "/"))
	return path == "/new-client" || strings.HasSuffix(path, "/new-client")
}

// EjudgeJudgeURL превращает ссылку ejudge из клиентской (new-client) в
// судейскую (new-judge): преподавателю задача открывается в режиме судьи —
// видно условие, посылки всех участников и разбор. Судейский вход адресуется
// контестом (…/new-judge?contest_id=N), номер задачи в нём не используется.
// Не-ejudge ссылки и ссылки без contest_id возвращаются как есть.
func EjudgeJudgeURL(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || !isEjudgeNewClientPath(u.Path) {
		return rawURL
	}
	contestID, err := strconv.Atoi(strings.TrimSpace(u.Query().Get("contest_id")))
	if err != nil || contestID <= 0 {
		return rawURL
	}
	host := u.Hostname()
	if host == "" {
		return rawURL
	}
	scheme := u.Scheme
	if scheme == "" {
		scheme = "https"
	}
	// Путь может быть с префиксом (…/cgi-bin/new-client) — меняем только имя.
	path := strings.TrimRight(u.Path, "/")
	judgePath := path[:len(path)-len("new-client")] + "new-judge"
	return fmt.Sprintf("%s://%s%s?contest_id=%d", scheme, u.Host, judgePath, contestID)
}

// EjudgeTaskURL — разобранная ссылка ejudge new-client.
type EjudgeTaskURL struct {
	Host      string
	ContestID int
	ProbID    int // 0 — ссылка на весь контест (разворачивается в отдельные задачи)
}

// ParseEjudgeTaskURL распознаёт ссылку ejudge new-client (по форме URL, без
// привязки к конкретному хосту). Возвращает (…, true), если это ссылка на контест
// (contest_id без prob_id) или на задачу (contest_id + prob_id). host в нижнем
// регистре.
func ParseEjudgeTaskURL(rawURL string) (EjudgeTaskURL, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return EjudgeTaskURL{}, false
	}
	if !isEjudgeNewClientPath(u.Path) {
		return EjudgeTaskURL{}, false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return EjudgeTaskURL{}, false
	}
	q := u.Query()
	contestID, err := strconv.Atoi(strings.TrimSpace(q.Get("contest_id")))
	if err != nil || contestID <= 0 {
		return EjudgeTaskURL{}, false
	}
	out := EjudgeTaskURL{Host: host, ContestID: contestID}
	if probID, err := strconv.Atoi(strings.TrimSpace(q.Get("prob_id"))); err == nil && probID > 0 {
		out.ProbID = probID
	}
	return out, true
}

func splitPathSegments(path string) []string {
	parts := strings.Split(path, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		out = append(out, part)
	}
	return out
}

// SwapEjudgeLinksToJudge переводит все видимые ejudge-ссылки таблиц группы в
// судейский режим (new-judge). Применяется только к видам для преподавателей
// (по токену и в панели): ученикам ссылки остаются клиентскими. Сопоставление
// задач с посылками идёт по normalized_url и не затрагивается.
func SwapEjudgeLinksToJudge(standings *GeneratedGroupStandings) {
	if standings == nil {
		return
	}
	for i := range standings.Contests {
		c := &standings.Contests[i]
		for j := range c.Tasks {
			c.Tasks[j].URL = EjudgeJudgeURL(c.Tasks[j].URL)
		}
		for j := range c.Subcontests {
			for k := range c.Subcontests[j].Tasks {
				c.Subcontests[j].Tasks[k].URL = EjudgeJudgeURL(c.Subcontests[j].Tasks[k].URL)
			}
		}
		for j := range c.Materials {
			c.Materials[j].URL = EjudgeJudgeURL(c.Materials[j].URL)
		}
		// Ссылка «посылки по контесту» в сводной — туда же, в судейский режим.
		c.SourceURL = EjudgeJudgeURL(c.SourceURL)
	}
}

// SwapEjudgeLinksInCourseStats — то же для ссылок в сигналах темпа курса
// (застревания, брошенные задачи) в профиле ученика и у участников.
func SwapEjudgeLinksInCourseStats(stats []StudentCourseStats) {
	swap := func(sigs []CourseTaskSignal) {
		for i := range sigs {
			sigs[i].URL = EjudgeJudgeURL(sigs[i].URL)
		}
	}
	for i := range stats {
		swap(stats[i].Stuck)
		swap(stats[i].Abandoned)
		if stats[i].Global != nil {
			swap(stats[i].Global.Stuck)
			swap(stats[i].Global.Abandoned)
		}
	}
}

// ── Фильтры прогонов ejudge ──────────────────────────────────────────────────
//
// В судейском интерфейсе ejudge нельзя сослаться на конкретного ученика или
// задачу: вход адресуется контестом, а внутри показаны прогоны всех участников.
// Зато там есть поле «фильтр» на своём языке выражений, и нужную выборку можно
// подготовить заранее — строку кладём преподавателю в буфер обмена при переходе.
//
// Из языка фильтров нам нужны два поля (ejudge, style/filter_expr.html):
//
//	login — регистрационное имя участника (строка);
//	prob  — КОРОТКОЕ ИМЯ задачи (строка), а не числовой prob_id из адреса
//	        клиентского интерфейса: в языке фильтров prob_id — синоним prob.
//
// Строки берутся в двойные кавычки; внутри двойных кавычек своих кавычек быть
// не может, поэтому значение с кавычкой берётся в одинарные.

// EjudgeRunFilter собирает выражение фильтра прогонов: по ученику, по задаче
// или по обоим. Пустые части опускаются; нечего фильтровать — пустая строка.
func EjudgeRunFilter(login, prob string) string {
	parts := make([]string, 0, 2)
	if term := ejudgeFilterTerm("login", login); term != "" {
		parts = append(parts, term)
	}
	if term := ejudgeFilterTerm("prob", prob); term != "" {
		parts = append(parts, term)
	}
	return strings.Join(parts, " && ")
}

// ejudgeFilterTerm — одно сравнение «поле == значение». Значение, которое
// нельзя представить строковым литералом (есть и кавычка, и апостроф),
// пропускается: лучше фильтр из одной части, чем синтаксически битый.
func ejudgeFilterTerm(field, value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	hasQuote := strings.Contains(value, `"`)
	hasApostrophe := strings.Contains(value, "'")
	switch {
	case !hasQuote:
		return field + ` == "` + value + `"`
	case !hasApostrophe:
		return field + ` == '` + value + `'`
	default:
		return ""
	}
}

// IsEjudgeJudgeURL — ссылка ведёт в судейский интерфейс ejudge (new-judge).
// По ней отличается вид преподавателя от ученического: сервер подменяет ссылки
// на судейские только при праве view.judge_links (см. SwapEjudgeLinksToJudge).
func IsEjudgeJudgeURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	path := strings.ToLower(strings.TrimRight(u.Path, "/"))
	return path == "/new-judge" || strings.HasSuffix(path, "/new-judge")
}

// StripEjudgeFilterData убирает из публичного ответа данные, нужные только для
// судейского фильтра: логины ejudge в строках и служебные поля задач. Логин —
// половина учётки участника, и публиковать его всем незачем; без права
// view.judge_links фильтр всё равно не показывается.
//
// Строки в отдаваемой из кэша копии разделяются с оригиналом (CloneForServe их
// не копирует), поэтому затронутые строки и их карты аккаунтов пересобираются
// заново, без мутации общих данных.
func StripEjudgeFilterData(standings *GeneratedGroupStandings) {
	if standings == nil {
		return
	}
	for ci := range standings.Contests {
		c := &standings.Contests[ci]

		sites := make(map[string]struct{})
		// Контестная ссылка «посылки по контесту» тоже несёт сайт ejudge.
		if c.EjudgeSite != "" {
			sites[c.EjudgeSite] = struct{}{}
			c.EjudgeSite = ""
		}
		clear := func(tasks []GeneratedTask) {
			for j := range tasks {
				if tasks[j].EjudgeSite != "" {
					sites[tasks[j].EjudgeSite] = struct{}{}
				}
				tasks[j].EjudgeSite = ""
				tasks[j].EjudgeProb = ""
			}
		}
		clear(c.Tasks)
		for j := range c.Subcontests {
			clear(c.Subcontests[j].Tasks)
		}
		if len(sites) == 0 {
			continue
		}

		// Затронуты ли строки вообще: у ученика может не быть аккаунта ejudge.
		affected := false
		for _, row := range c.Rows {
			for site := range sites {
				if _, ok := row.Accounts[site]; ok {
					affected = true
					break
				}
			}
			if affected {
				break
			}
		}
		if !affected {
			continue
		}

		rows := make([]GeneratedRow, len(c.Rows))
		for ri, row := range c.Rows {
			if len(row.Accounts) > 0 {
				accounts := make(map[string]string, len(row.Accounts))
				for site, id := range row.Accounts {
					if _, drop := sites[site]; drop {
						continue
					}
					accounts[site] = id
				}
				if len(accounts) == 0 {
					accounts = nil
				}
				row.Accounts = accounts
			}
			rows[ri] = row
		}
		c.Rows = rows
	}
}
