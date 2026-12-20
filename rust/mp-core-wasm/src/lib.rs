#![allow(dead_code, unused_imports)]

#[path = "../../../third_party/MoviePilot-Rust/src/support/mod.rs"]
mod support;
#[path = "../../../third_party/MoviePilot-Rust/src/metainfo/mod.rs"]
mod metainfo;
#[path = "../../../third_party/MoviePilot-Rust/src/filter/mod.rs"]
mod filter;
#[path = "../../../third_party/MoviePilot-Rust/src/rss/mod.rs"]
mod rss;

use serde::{Deserialize, Serialize};
use std::collections::HashMap;
use std::slice;
use std::sync::Arc;

#[no_mangle]
pub extern "C" fn alloc(len: usize) -> *mut u8 {
    let mut buf = Vec::<u8>::with_capacity(len);
    let ptr = buf.as_mut_ptr();
    std::mem::forget(buf);
    ptr
}

#[no_mangle]
pub unsafe extern "C" fn dealloc(ptr: *mut u8, len: usize) {
    if !ptr.is_null() && len > 0 {
        let _ = Vec::from_raw_parts(ptr, 0, len);
    }
}

unsafe fn read_input<'a>(ptr: u32, len: u32) -> &'a [u8] {
    if ptr == 0 || len == 0 {
        return &[];
    }
    slice::from_raw_parts(ptr as *const u8, len as usize)
}

fn write_output(bytes: Vec<u8>) -> u64 {
    let len = bytes.len() as u64;
    let boxed = bytes.into_boxed_slice();
    let ptr = Box::into_raw(boxed) as *mut u8 as u64;
    (ptr << 32) | len
}

fn encode_json<T: Serialize>(val: &T) -> u64 {
    let bytes = serde_json::to_vec(val)
        .unwrap_or_else(|e| format!("{{\"error\":\"{}\"}}", e).into_bytes());
    write_output(bytes)
}

#[derive(Deserialize, Default)]
struct MetaOptionsReq {
    #[serde(default)]
    custom_words: Vec<String>,
    #[serde(default)]
    media_exts: Vec<String>,
    #[serde(default)]
    release_groups: String,
    #[serde(default)]
    customization_patterns: Vec<String>,
    #[serde(default)]
    content_variant_rules: Vec<String>,
    #[serde(default)]
    streaming_platforms: HashMap<String, String>,
}

impl From<MetaOptionsReq> for metainfo::ParseOptionsInput {
    fn from(o: MetaOptionsReq) -> Self {
        Self {
            custom_words: o.custom_words,
            media_exts: o.media_exts,
            release_groups: o.release_groups,
            customization_patterns: o.customization_patterns,
            content_variant_rules: o.content_variant_rules,
            streaming_platforms: o.streaming_platforms,
        }
    }
}

fn resolve_options(
    cache_key: Option<&str>,
    options: Option<MetaOptionsReq>,
) -> Arc<metainfo::ParseOptions> {
    if let Some(key) = cache_key.filter(|k| !k.is_empty()) {
        if let Some(cached) = metainfo::ParseOptions::get_cached_by_external_key(key) {
            return cached;
        }
        if let Some(opts) = options {
            return metainfo::ParseOptions::cached_by_external_key_from_input(
                key.to_string(),
                opts.into(),
            );
        }
    }
    match options {
        Some(o) => metainfo::ParseOptions::cached_from_input(o.into()),
        None => metainfo::ParseOptions::empty(),
    }
}

#[derive(Deserialize)]
struct SetOptionsReq {
    cache_key: String,
    #[serde(default)]
    options: MetaOptionsReq,
}

#[derive(Serialize)]
struct SetOptionsResp {
    ok: bool,
    cache_key: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

fn set_options_inner(input: &[u8]) -> SetOptionsResp {
    let req: SetOptionsReq = match serde_json::from_slice(input) {
        Ok(r) => r,
        Err(e) => {
            return SetOptionsResp {
                ok: false,
                cache_key: String::new(),
                error: Some(e.to_string()),
            }
        }
    };
    if req.cache_key.trim().is_empty() {
        return SetOptionsResp {
            ok: false,
            cache_key: String::new(),
            error: Some("cache_key is required".to_string()),
        };
    }
    let _ = metainfo::ParseOptions::cached_by_external_key_from_input(
        req.cache_key.clone(),
        req.options.into(),
    );
    SetOptionsResp {
        ok: true,
        cache_key: req.cache_key,
        error: None,
    }
}

#[no_mangle]
pub unsafe extern "C" fn set_options(ptr: u32, len: u32) -> u64 {
    encode_json(&set_options_inner(read_input(ptr, len)))
}

#[derive(Deserialize)]
struct MetaItemReq {
    title: String,
    #[serde(default)]
    subtitle: Option<String>,
    #[serde(default = "default_true")]
    isfile: bool,
}

fn default_true() -> bool {
    true
}

#[derive(Deserialize)]
struct MetaBatchReq {
    items: Vec<MetaItemReq>,
    #[serde(default)]
    cache_key: Option<String>,
    #[serde(default)]
    options: Option<MetaOptionsReq>,
}

#[derive(Deserialize)]
struct MetaPathReq {
    path: String,
    #[serde(default)]
    cache_key: Option<String>,
    #[serde(default)]
    options: Option<MetaOptionsReq>,
}

#[derive(Serialize)]
struct MetaOut {
    kind: String,
    title: String,
    media_type: String,
    cn_name: Option<String>,
    en_name: Option<String>,
    original_name: Option<String>,
    year: Option<String>,
    begin_season: Option<i64>,
    end_season: Option<i64>,
    total_season: i64,
    begin_episode: Option<i64>,
    end_episode: Option<i64>,
    total_episode: i64,
    part: Option<String>,
    resource_type: Option<String>,
    resource_effect: Option<String>,
    resource_pix: Option<String>,
    resource_team: Option<String>,
    customization: Option<String>,
    web_source: Option<String>,
    video_encode: Option<String>,
    video_bit: Option<String>,
    audio_encode: Option<String>,
    tmdbid: Option<i64>,
    doubanid: Option<String>,
    fps: Option<i64>,
    subtitle_flag: bool,
    apply_words: Vec<String>,
}

impl From<metainfo::MetaResult> for MetaOut {
    fn from(m: metainfo::MetaResult) -> Self {
        Self {
            kind: m.kind,
            title: m.title,
            media_type: m.media_type,
            cn_name: m.cn_name,
            en_name: m.en_name,
            original_name: m.original_name,
            year: m.year,
            begin_season: m.begin_season,
            end_season: m.end_season,
            total_season: m.total_season,
            begin_episode: m.begin_episode,
            end_episode: m.end_episode,
            total_episode: m.total_episode,
            part: m.part,
            resource_type: m.resource_type,
            resource_effect: m.resource_effect,
            resource_pix: m.resource_pix,
            resource_team: m.resource_team,
            customization: m.customization,
            web_source: m.web_source,
            video_encode: m.video_encode,
            video_bit: m.video_bit,
            audio_encode: m.audio_encode,
            tmdbid: m.tmdbid,
            doubanid: m.doubanid,
            fps: m.fps,
            subtitle_flag: m.subtitle_flag,
            apply_words: m.apply_words,
        }
    }
}

#[derive(Serialize)]
struct MetaBatchResp {
    results: Vec<MetaOut>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

fn parse_meta_batch_inner(input: &[u8]) -> MetaBatchResp {
    let req: MetaBatchReq = match serde_json::from_slice(input) {
        Ok(r) => r,
        Err(e) => {
            return MetaBatchResp {
                results: Vec::new(),
                error: Some(e.to_string()),
            }
        }
    };
    let opts = resolve_options(req.cache_key.as_deref(), req.options);
    let results = req
        .items
        .into_iter()
        .map(|it| {
            metainfo::build_meta_info(&it.title, it.subtitle.as_deref(), opts.as_ref(), it.isfile)
                .into()
        })
        .collect();
    MetaBatchResp {
        results,
        error: None,
    }
}

#[no_mangle]
pub unsafe extern "C" fn parse_meta_batch(ptr: u32, len: u32) -> u64 {
    encode_json(&parse_meta_batch_inner(read_input(ptr, len)))
}

#[no_mangle]
pub unsafe extern "C" fn parse_meta_path(ptr: u32, len: u32) -> u64 {
    let input = read_input(ptr, len);
    let req: MetaPathReq = match serde_json::from_slice(input) {
        Ok(r) => r,
        Err(e) => {
            return encode_json(&serde_json::json!({"error": e.to_string()}));
        }
    };
    let opts = resolve_options(req.cache_key.as_deref(), req.options);
    let out: MetaOut = metainfo::build_meta_path(&req.path, opts.as_ref()).into();
    encode_json(&out)
}

#[derive(Deserialize)]
struct FilterGroupReq {
    name: String,
    rule_string: String,
}

#[derive(Deserialize, Default)]
struct RuleSpecReq {
    #[serde(default)]
    tmdb: HashMap<String, String>,
    #[serde(default)]
    includes: Vec<String>,
    #[serde(default)]
    excludes: Vec<String>,
    #[serde(default)]
    size_range: Option<String>,
    #[serde(default)]
    seeders: Option<i64>,
    #[serde(default)]
    download_factor: Option<f64>,
    #[serde(default)]
    publish_time: Option<String>,
    #[serde(default)]
    match_fields: Vec<String>,
}

#[derive(Deserialize)]
struct TorrentReq {
    #[serde(default)]
    site_name: String,
    title: String,
    #[serde(default)]
    description: String,
    #[serde(default)]
    labels: Vec<String>,
    #[serde(default)]
    fields: HashMap<String, Vec<String>>,
    #[serde(default)]
    size: f64,
    #[serde(default)]
    seeders: i64,
    #[serde(default)]
    downloadvolumefactor: Option<f64>,
    #[serde(default)]
    pub_minutes: f64,
}

#[derive(Deserialize)]
struct FilterReq {
    groups: Vec<FilterGroupReq>,
    rules: HashMap<String, RuleSpecReq>,
    torrents: Vec<TorrentReq>,
    #[serde(default)]
    media_values: HashMap<String, Vec<String>>,
    #[serde(default)]
    cache_key: Option<String>,
    #[serde(default)]
    options: Option<MetaOptionsReq>,
    #[serde(default)]
    collect_trace: bool,
}

#[derive(Serialize)]
struct FilterMatchOut {
    index: usize,
    priority: i64,
}

#[derive(Serialize)]
struct FilterResp {
    matches: Vec<FilterMatchOut>,
    traces: Vec<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

#[no_mangle]
pub unsafe extern "C" fn filter_torrents_json(ptr: u32, len: u32) -> u64 {
    let input = read_input(ptr, len);
    let req: FilterReq = match serde_json::from_slice(input) {
        Ok(r) => r,
        Err(e) => {
            return encode_json(&FilterResp {
                matches: vec![],
                traces: vec![],
                error: Some(e.to_string()),
            })
        }
    };
    let groups: Vec<filter::FilterGroup> = req
        .groups
        .into_iter()
        .filter_map(|g| filter::FilterGroup::new(g.name, g.rule_string))
        .collect();
    let rule_map: HashMap<String, filter::RuleSpec> = req
        .rules
        .into_iter()
        .map(|(k, v)| {
            (
                k,
                filter::RuleSpec {
                    tmdb: v.tmdb,
                    includes: v.includes,
                    excludes: v.excludes,
                    size_range: v.size_range,
                    seeders: v.seeders,
                    download_factor: v.download_factor,
                    publish_time: v.publish_time,
                    match_fields: v.match_fields,
                },
            )
        })
        .collect();
    let matcher = filter::RuleMatcher::new(rule_map);
    let torrents: Vec<filter::TorrentSnapshot> = req
        .torrents
        .into_iter()
        .map(|t| {
            filter::TorrentSnapshot::new(
                t.site_name,
                t.title,
                t.description,
                t.labels,
                t.fields,
                t.size,
                t.seeders,
                t.downloadvolumefactor,
                t.pub_minutes,
            )
        })
        .collect();
    let media = filter::MediaSnapshot::new(!req.media_values.is_empty(), req.media_values);
    let opts = resolve_options(req.cache_key.as_deref(), req.options);
    match filter::filter_torrents(
        &groups,
        &torrents,
        &matcher,
        &media,
        &opts,
        req.collect_trace,
    ) {
        Ok((matched, traces)) => encode_json(&FilterResp {
            matches: matched
                .into_iter()
                .map(|(index, priority)| FilterMatchOut { index, priority })
                .collect(),
            traces,
            error: None,
        }),
        Err(e) => encode_json(&FilterResp {
            matches: vec![],
            traces: vec![],
            error: Some(e.to_string()),
        }),
    }
}

#[derive(Deserialize)]
struct RssReq {
    xml: String,
    #[serde(default = "default_max_rss")]
    max_items: usize,
}

fn default_max_rss() -> usize {
    500
}

#[derive(Serialize)]
struct RssItemOut {
    title: String,
    description: String,
    link: String,
    enclosure: String,
    size: i64,
    pubdate: String,
    nickname: String,
}

#[derive(Serialize)]
struct RssResp {
    items: Vec<RssItemOut>,
    #[serde(skip_serializing_if = "Option::is_none")]
    error: Option<String>,
}

fn parse_rss_inner(input: &[u8]) -> RssResp {
    let req: RssReq = match serde_json::from_slice(input) {
        Ok(r) => r,
        Err(e) => {
            return RssResp {
                items: vec![],
                error: Some(e.to_string()),
            }
        }
    };
    match rss::parse_rss_items(&req.xml, req.max_items) {
        Ok(items) => RssResp {
            items: items
                .into_iter()
                .map(|i| RssItemOut {
                    title: i.title,
                    description: i.description,
                    link: i.link,
                    enclosure: i.enclosure,
                    size: i.size,
                    pubdate: i.pubdate,
                    nickname: i.nickname,
                })
                .collect(),
            error: None,
        },
        Err(e) => RssResp {
            items: vec![],
            error: Some(e.to_string()),
        },
    }
}

#[no_mangle]
pub unsafe extern "C" fn parse_rss_json(ptr: u32, len: u32) -> u64 {
    encode_json(&parse_rss_inner(read_input(ptr, len)))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parse_meta_batch_and_options_cache_work() {
        let set_out = set_options_inner(br#"{"cache_key":"test-v1","options":{"custom_words":["DemoWord"]}}"#);
        assert!(set_out.ok);
        assert!(set_out.error.is_none());

        let resp = parse_meta_batch_inner(
            r#"{"cache_key":"test-v1","items":[{"title":"Dune.Part.Two.2024.2160p.WEB-DL.H265-DemoGrp","subtitle":"沙丘2","isfile":false}]}"#.as_bytes(),
        );
        assert!(resp.error.is_none());
        assert_eq!(resp.results.len(), 1);
        assert_eq!(resp.results[0].year.as_deref(), Some("2024"));
        assert_eq!(resp.results[0].resource_pix.as_deref(), Some("2160p"));
    }

    #[test]
    fn parse_rss_json_extracts_items_and_handles_invalid_json() {
        let rss_req = serde_json::json!({
            "xml": r#"<rss><channel><item><title>Demo.Show.S01E01.1080p</title><link>https://example.test/1</link><enclosure url="https://example.test/1.torrent" length="1024"/></item></channel></rss>"#,
            "max_items": 10
        })
        .to_string();
        let resp = parse_rss_inner(rss_req.as_bytes());
        assert!(resp.error.is_none());
        assert_eq!(resp.items.len(), 1);

        let bad = parse_rss_inner(b"{not-json");
        assert!(bad.error.is_some());
    }
}
