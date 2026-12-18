package server

import "testing"

func termsContain(terms []string, want string) bool {
	for _, t := range terms {
		if t == want {
			return true
		}
	}
	return false
}

func TestKnowledgeTermsNoASCIIBigrams(t *testing.T) {
	// An English word must stay whole: bigrams like "sh"/"ir" would match
	// almost every document in the corpora.
	terms := knowledgeTerms("shiro")
	if len(terms) != 1 || terms[0] != "shiro" {
		t.Fatalf("knowledgeTerms(\"shiro\") = %v, want [shiro]", terms)
	}
	// Multi-word English queries split on whitespace only.
	terms = knowledgeTerms("SSTI payload")
	if !termsContain(terms, "ssti") || !termsContain(terms, "payload") {
		t.Fatalf("knowledgeTerms(\"SSTI payload\") = %v", terms)
	}
	// A CVE id stays one term (hyphens are not separators).
	terms = knowledgeTerms("CVE-2021-44228")
	if !termsContain(terms, "cve-2021-44228") {
		t.Fatalf("knowledgeTerms(CVE) = %v", terms)
	}
}

func TestKnowledgeTermsCJKCJKBigrams(t *testing.T) {
	terms := knowledgeTerms("文件上传绕过")
	for _, want := range []string{"文件上传绕过", "文件", "上传", "绕过"} {
		if !termsContain(terms, want) {
			t.Fatalf("knowledgeTerms(文件上传绕过) missing %q: %v", want, terms)
		}
	}
	// Mixed CJK + ASCII: bigrams only on the CJK run.
	terms = knowledgeTerms("shiro 反序列化")
	if !termsContain(terms, "shiro") || !termsContain(terms, "序列") {
		t.Fatalf("mixed terms = %v", terms)
	}
	if termsContain(terms, "sh") || termsContain(terms, "hi") {
		t.Fatalf("ASCII bigrams leaked: %v", terms)
	}
}