package singleton

import "testing"

func TestLanguageCatalogRejectsPathTraversal(t *testing.T) {
	messages, ok, err := LanguageMessages("../zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if ok || messages != nil {
		t.Fatalf("unexpected messages for unsafe code: %#v", messages)
	}
	messages, ok, err = LanguageMessages("zh-cn")
	if err != nil {
		t.Fatal(err)
	}
	if ok || messages != nil {
		t.Fatalf("lowercase code must not match: %#v", messages)
	}
}

func TestLanguageCatalogLoadsEmbeddedFiles(t *testing.T) {
	catalog, err := LanguageCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog) < 4 {
		t.Fatalf("expected embedded languages, got %#v", catalog)
	}
	if catalog[0].Code != "zh-CN" || catalog[0].File != "/api/language/zh-CN" {
		t.Fatalf("unexpected first language: %#v", catalog[0])
	}
	messages, ok, err := LanguageMessages("zh-CN")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || messages["Server"]["other"] == "" {
		t.Fatalf("zh-CN Server message missing: %#v", messages["Server"])
	}
	if _, ok, err = LanguageMessages("xx-YY"); err != nil || ok {
		t.Fatalf("unknown language should be absent, ok=%v err=%v", ok, err)
	}
}
