package api

// Collabora discovery 解析与代理的单测：XML 解析是纯函数，不触网络。

import (
	"strings"
	"testing"
)

const discoveryXML = `<?xml version="1.0" encoding="utf-8"?>
<wopi-discovery>
 <app name="libreoffice">
  <action ext="docx" name="edit" urlsrc="https://office.qingmulife.cn/browser/8a6d1fa/libreoffice.html"/>
  <action ext="pptx" name="edit" urlsrc="https://office.qingmulife.cn/browser/8a6d1fa/impress.html"/>
 </app>
 <app name="libreoffice">
  <action ext="xlsx" name="edit" urlsrc="https://office.qingmulife.cn/browser/8a6d1fa/xlsx.html"/>
  <action ext="docx" name="view" urlsrc="https://office.qingmulife.cn/browser/8a6d1fa/view.html"/>
 </app>
</wopi-discovery>`

func TestParseDiscoveryPrefersEditAction(t *testing.T) {
	got := parseDiscovery([]byte(discoveryXML))
	if got["docx"] != "https://office.qingmulife.cn/browser/8a6d1fa/libreoffice.html" {
		t.Fatalf("docx urlsrc = %q", got["docx"])
	}
	if got["pptx"] == "" || got["xlsx"] == "" {
		t.Fatalf("pptx/xlsx 缺失: %v", got)
	}
}

func TestParseDiscoveryRejectsGarbage(t *testing.T) {
	if got := parseDiscovery([]byte("<html>not xml</html>")); len(got) != 0 {
		t.Fatalf("非 discovery XML 应返回空: %v", got)
	}
	if got := parseDiscovery([]byte(strings.Repeat("<a>", 10))); len(got) != 0 {
		t.Fatalf("坏 XML 应返回空: %v", got)
	}
}
