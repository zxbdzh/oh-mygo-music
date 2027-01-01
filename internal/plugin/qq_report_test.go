package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"mygo-music/internal/music"
)

// 模拟 JS 只返回报告，宿主单独提交到原凭据项，失败不改变旧记录。
func TestQQReportCredentialCommit(t *testing.T) {
	store := &memoryCredentials{values: map[string]string{}}
	previous := systemCredentials
	systemCredentials = store
	t.Cleanup(func() { systemCredentials = previous })
	p := load(t, `{"id":"qqmusic"}`, `
 export function qqReportV1({period,key}) {
  const generation="a".repeat(64);
  const owner="guest:"+generation;
  if (key) host.storage.set("qqmusic.reportGeneration",generation);
  if (!key) {
   const saved=JSON.parse(host.credentials.get("qqmusicApiKey"));
   if (saved.owner !== owner || saved.key !== "qmk-fixture") return {code:"unconfirmed"};
  }
  return {owner,statistics:{schema:1,period,periods:["today","week","month"]},
    footprint:{sections:[{tracks:[{id:"1",name:"Song"}]}]}};
 }`)
	target := p.credentialTarget(qqReportKey)
	store.values[target] = "qmk-legacy"
	ctx := context.Background()
	r := p.QQReport(ctx, "today", "qmk-fixture")
	if r.Code != "" || r.Statistics == nil || r.Footprint.Sections[0].Tracks[0].Source != "qqmusic" || store.values[target] != "qmk-legacy" {
		t.Fatal("verification changed storage or lost the empty report")
	}
	store.writeErr = errors.New("qmk-fixture")
	if err := p.SaveQQReportKey("qmk-fixture", r.Owner); err == nil || strings.Contains(err.Error(), "qmk-") || store.values[target] != "qmk-legacy" {
		t.Fatal("unsafe write failure")
	}
	store.writeErr = nil
	if err := p.SaveQQReportKey("qmk-fixture", r.Owner); err != nil {
		t.Fatal(err)
	}
	if len(store.values) != 1 || !json.Valid([]byte(store.values[target])) || p.QQReport(ctx, "week", "").Statistics == nil {
		t.Fatal("saved binding not reusable")
	}
	store.readErr = errors.New("store offline")
	if p.SaveQQReportKey("qmk-replace", r.Owner) == nil || p.RemoveQQReportKey() == nil {
		t.Fatal("unreadable credential overwritten")
	}
	store.readErr = nil
	old := store.values[target]
	p.storage["qqmusic.auth.v1"] = json.RawMessage(`{"musicid":"12345"}`)
	if p.QQReportCurrent(r.Owner) || p.SaveQQReportKey("qmk-late", r.Owner) != music.ErrQQReportChanged || store.values[target] != old {
		t.Fatal("late guest result committed after login")
	}
	delete(p.storage, "qqmusic.auth.v1")
	delete(p.storage, "qqmusic.reportGeneration")
	if p.QQReportCurrent(r.Owner) || p.SaveQQReportKey("qmk-late", r.Owner) != music.ErrQQReportChanged || store.values[target] != old {
		t.Fatal("old guest binding was restored")
	}
	if err := p.RemoveQQReportKey(); err != nil || len(store.values) != 0 {
		t.Fatal("credential not removed")
	}
}

// 以前整份报告按 Key 格式过滤，普通歌名也会被拒绝；仅拦截实际凭据的回显。
func TestQQReportKeyLikeNames(t *testing.T) {
	store := &memoryCredentials{values: map[string]string{}}
	previous := systemCredentials
	systemCredentials = store
	t.Cleanup(func() { systemCredentials = previous })
	p := load(t, `{"id":"qqmusic"}`, `
 export function qqReportV1({period,key}) {
   const used = key || JSON.parse(host.credentials.get("qqmusicApiKey")).key;
   const name = period === "today" ? "qmk-demo" : "echo: " + used;
   return {owner:"guest:"+"a".repeat(64),
     statistics:{schema:1,period,periods:["today","week"],topSongs:[{name}]},
     footprint:{sections:[{tracks:[{id:"1",name}]}]}};
 }`)
	store.values[p.credentialTarget(qqReportKey)] = `{"key":"qmk-saved-fixture"}`
	for _, key := range []string{"qmk-candidate-fixture", ""} {
		r := p.QQReport(context.Background(), "today", key)
		if r.Code != "" || r.Statistics.TopSongs[0].Name != "qmk-demo" || r.Footprint.Sections[0].Tracks[0].Name != "qmk-demo" {
			t.Fatal("ordinary song name was rejected or changed")
		}
		r = p.QQReport(context.Background(), "week", key)
		if r.Code != "malformed" || r.Statistics != nil || r.Footprint != nil {
			t.Fatal("credential echo reached the report")
		}
	}
}

// 试填的 Key 在进入凭据库之前也必须从脚本日志、异常和错误响应中隔离。
func TestQQReportRedaction(t *testing.T) {
	p := load(t, `{"id":"qqmusic"}`, `
 export function qqReportV1({key,period}){
  console.warn("report",key);
  if(period==="today") throw new Error("failure "+key);
  return {code:key};
 }`)
	var output bytes.Buffer
	old := log.Writer()
	log.SetOutput(&output)
	defer log.SetOutput(old)
	const key = "qmk-redaction-fixture"
	p.diagnostics.remember("qmk-redaction")
	for _, period := range []string{"today", "week"} {
		r := p.QQReport(context.Background(), period, key)
		if r.Code == "" || strings.Contains(r.Code, key) || strings.Contains(output.String(), "-fixture") {
			t.Fatal("unsafe report error or log")
		}
	}
	if p.QQReport(context.Background(), "today", "wrong").Code != "format" {
		t.Fatal("invalid key reached JS")
	}
}

// 用两个本机端口经过真实插件 fetch，307 不能把报告请求或 Authorization 发往第二站。
func TestQQReportRedirect(t *testing.T) {
	var first, second atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { second.Add(1) }))
	defer target.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer qmk-redirect-fixture" {
			first.Add(1)
		}
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	p := load(t, `{"id":"qqmusic","permissions":{"network":["*"]}}`, `
 export async function qqReportV1({key,signal}) {
   try {
    await fetch(`+strconv.Quote(origin.URL)+`,{method:"POST",redirect:"error",signal,headers:{Authorization:"Bearer "+key}});
    return {code:"malformed"};
   } catch {return {code:"network"}}
 }`)
	r := p.QQReport(context.Background(), "today", "qmk-redirect-fixture")
	if r.Code != "network" || first.Load() != 1 || second.Load() != 0 {
		t.Fatalf("redirect not blocked: %s, calls %d/%d", r.Code, first.Load(), second.Load())
	}
}
