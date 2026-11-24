package singleton

import (
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"github.com/railzen/beacon/model"
	"github.com/railzen/beacon/resource"
)

// languageCodePattern 只接受 xx-YY 形式，避免把请求路径拼进嵌入式文件名。
var languageCodePattern = regexp.MustCompile(`^[a-z]{2}-[A-Z]{2}$`)

var extraLanguageNames = map[string]string{
	"es-ES": "Español",
}

type LanguageInfo struct {
	Code string `json:"code"`
	Name string `json:"name"`
	File string `json:"file"`
}

type languageCatalog struct {
	once      sync.Once
	siteOrder []LanguageInfo
	messages  map[string]map[string]map[string]string
	err       error
}

var languages languageCatalog

func loadLanguageCatalog() {
	languages.messages = map[string]map[string]map[string]string{}
	entries, err := fs.ReadDir(resource.I18nFS, "l10n")
	if err != nil {
		languages.err = err
		return
	}
	codes := make([]string, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".toml") {
			continue
		}
		code := strings.TrimSuffix(name, ".toml")
		if !languageCodePattern.MatchString(code) {
			continue
		}
		body, err := fs.ReadFile(resource.I18nFS, "l10n/"+name)
		if err != nil {
			languages.err = err
			return
		}
		var messages map[string]map[string]string
		if err := toml.Unmarshal(body, &messages); err != nil {
			languages.err = fmt.Errorf("l10n %s: %w", code, err)
			return
		}
		languages.messages[code] = messages
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool {
		if codes[i] == "zh-CN" {
			return true
		}
		if codes[j] == "zh-CN" {
			return false
		}
		return codes[i] < codes[j]
	})
	languages.siteOrder = make([]LanguageInfo, 0, len(codes))
	for _, code := range codes {
		name := model.Languages[code]
		if name == "" {
			name = extraLanguageNames[code]
		}
		if name == "" {
			name = code
		}
		languages.siteOrder = append(languages.siteOrder, LanguageInfo{
			Code: code,
			Name: name,
			File: "/api/language/" + code,
		})
	}
}

// LanguageCatalog 返回可选语言。前端用它决定加载哪一份翻译文件。
func LanguageCatalog() ([]LanguageInfo, error) {
	languages.once.Do(loadLanguageCatalog)
	if languages.err != nil {
		return nil, languages.err
	}
	out := make([]LanguageInfo, len(languages.siteOrder))
	copy(out, languages.siteOrder)
	return out, nil
}

// LanguageMessages 返回某语言的全部文案。code 不在目录中时 ok 为 false。
func LanguageMessages(code string) (map[string]map[string]string, bool, error) {
	if !languageCodePattern.MatchString(code) {
		return nil, false, nil
	}
	languages.once.Do(loadLanguageCatalog)
	if languages.err != nil {
		return nil, false, languages.err
	}
	messages, ok := languages.messages[code]
	if !ok {
		return nil, false, nil
	}
	return messages, true, nil
}
