const QQ_API_URL = "https://u.y.qq.com/cgi-bin/musicu.fcg";
const QQ_UA =
  "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36";

function hash33(str) {
  let e = 0;
  for (let i = 0; i < str.length; i++) {
    e = (e + (e << 5) + str.charCodeAt(i)) | 0;
  }
  return 2147483647 & e;
}

function gtkHash(skey) {
  let hash = 5381;
  for (let i = 0; i < skey.length; i++) {
    hash += (hash << 5) + skey.charCodeAt(i);
  }
  return hash & 2147483647;
}

function parseSetCookies(setCookies) {
  const map = {};
  const list = Array.isArray(setCookies) ? setCookies : [];
  for (const raw of list) {
    const first = String(raw || "").split(";")[0];
    const eq = first.indexOf("=");
    if (eq > 0) {
      const k = first.slice(0, eq).trim();
      const v = first.slice(eq + 1).trim();
      if (k && v) map[k] = v;
    }
  }
  return map;
}

function parseCookieString(raw) {
  const map = {};
  for (const seg of String(raw || "").split(";")) {
    const eq = seg.indexOf("=");
    if (eq > 0) {
      const k = seg.slice(0, eq).trim();
      const v = seg.slice(eq + 1).trim();
      if (k && v) map[k] = v;
    }
  }
  return map;
}

function formatCookieMap(map) {
  return Object.keys(map)
    .filter((k) => map[k])
    .map((k) => k + "=" + map[k])
    .join("; ");
}

function qqHeaders(extra) {
  const headers = {
    Referer: "https://y.qq.com/",
    Origin: "https://y.qq.com",
    "User-Agent": QQ_UA,
  };
  const cookie = (host.secretGet() || "").trim();
  if (cookie) {
    headers.Cookie = cookie;
  }
  if (extra) {
    for (const key of Object.keys(extra)) {
      headers[key] = extra[key];
    }
  }
  return headers;
}

function extractUin(cookie) {
  if (!cookie) return "0";
  const match = cookie.match(/(?:^|;\s*)(?:uin|o_cookie|musicid|wxuin)=o?(\d+)/i);
  return match && match[1] ? match[1] : "0";
}

function postMusicu(payload) {
  const bodyStr = JSON.stringify(payload);
  const raw = host.httpRequest(
    JSON.stringify({
      url: QQ_API_URL,
      method: "POST",
      headers: qqHeaders({ "Content-Type": "application/json;charset=utf-8" }),
      body: bodyStr,
    }),
  );
  const resp = JSON.parse(raw);
  if (resp.error) {
    throw new Error("QQ 音乐网络请求失败: " + resp.error);
  }
  if (resp.status >= 400) {
    throw new Error("QQ 音乐接口返回异常状态码: " + resp.status);
  }
  return JSON.parse(resp.body);
}

function inferContainerAndBitrate(purl) {
  const low = purl.toLowerCase();
  if (low.includes(".flac")) {
    return { container: "flac", bitrate: 1000000 };
  }
  if (low.includes(".mp3")) {
    return { container: "mp3", bitrate: 320000 };
  }
  return { container: "m4a", bitrate: 128000 };
}

function extractMusicKey(cookie) {
  if (!cookie) return "";
  const map = parseCookieString(cookie);
  return map.qm_keyst || map.qqmusic_key || map.p_skey || map.skey || "";
}

function fetchMediaMid(songmid, uin, musickey) {
  const cached = host.storageGet("media_mid", songmid);
  if (cached) return cached;
  try {
    const comm = { uin: uin, format: "json", ct: 24, cv: 0 };
    if (musickey) {
      comm.authst = musickey;
      comm.tmeLoginType = 2;
    }
    const data = postMusicu(
      {
        comm: comm,
        songinfo: {
          method: "get_song_detail_yqq",
          module: "music.pf_song_detail_svr",
          param: { song_mid: songmid },
        },
      },
      false,
    );
    const file =
      data &&
      data.songinfo &&
      data.songinfo.data &&
      data.songinfo.data.track_info &&
      data.songinfo.data.track_info.file
        ? data.songinfo.data.track_info.file
        : null;
    const mediaMid = file && typeof file.media_mid === "string" ? file.media_mid.trim() : "";
    if (mediaMid) {
      host.storageSet("media_mid", songmid, mediaMid, 86400000);
      return mediaMid;
    }
  } catch (_e) {}
  return songmid;
}

function requestVkey(mid, uin, musickey, filename) {
  const param = {
    guid: "9244517832",
    songmid: [mid],
    songtype: [0],
    uin: uin,
    loginflag: 1,
    platform: "20",
  };
  if (filename) {
    param.filename = [filename];
  }
  const comm = { uin: uin, format: "json", ct: 24, cv: 0 };
  if (musickey) {
    comm.authst = musickey;
    comm.tmeLoginType = 2;
  }
  const data = postMusicu(
    {
      comm: comm,
      req_0: {
        module: "vkey.GetVkeyServer",
        method: "CgiGetVkey",
        param: param,
      },
    },
    false,
  );
  const body = data && data.req_0 && data.req_0.data ? data.req_0.data : null;
  const info = body && Array.isArray(body.midurlinfo) ? body.midurlinfo[0] : null;
  const purl = info && typeof info.purl === "string" ? info.purl.trim() : "";
  if (!purl) {
    return null;
  }
  const sipList = Array.isArray(body.sip) ? body.sip.filter((s) => typeof s === "string" && s) : [];
  const base =
    sipList.find((s) => s.startsWith("https://")) ||
    sipList.find((s) => s.startsWith("http://")) ||
    "https://isure.stream.qqmusic.qq.com/";
  const fullUrl = purl.startsWith("http://") || purl.startsWith("https://") ? purl : base + purl;
  return { url: fullUrl, purl: purl };
}

function parsePtuiCb(body) {
  const raw = String(body || "").trim();
  const start = raw.indexOf("ptuiCB(");
  if (start < 0) return null;
  const end = raw.lastIndexOf(")");
  if (end <= start + 7) return null;
  const inner = raw.slice(start + 7, end);
  const parts = [];
  let cur = "";
  let inQuote = false;
  let escaped = false;
  for (let i = 0; i < inner.length; i++) {
    const ch = inner[i];
    if (escaped) {
      cur += ch;
      escaped = false;
      continue;
    }
    if (ch === "\\") {
      escaped = true;
      continue;
    }
    if (ch === "'") {
      if (inQuote) {
        parts.push(cur);
        cur = "";
        inQuote = false;
      } else {
        inQuote = true;
      }
      continue;
    }
    if (inQuote) {
      cur += ch;
    }
  }
  return parts.length >= 4 ? parts : null;
}

function exchangeQqConnectSession(redirectUrl, nickname, seedCookies) {
  const cookies = {};
  if (seedCookies) {
    for (const k of Object.keys(seedCookies)) {
      if (seedCookies[k]) cookies[k] = seedCookies[k];
    }
  }
  let nextUrl = redirectUrl;
  for (let hop = 0; hop < 3 && nextUrl; hop++) {
    const reqHeaders = {
      Referer: "https://xui.ptlogin2.qq.com/",
      "User-Agent": QQ_UA,
    };
    const cookieHeader = formatCookieMap(cookies);
    if (cookieHeader) {
      reqHeaders.Cookie = cookieHeader;
    }
    const hopResp = JSON.parse(
      host.httpRequest(
        JSON.stringify({
          url: nextUrl,
          method: "GET",
          headers: reqHeaders,
          follow_redirects: false,
        }),
      ),
    );
    if (hopResp.error) {
      throw new Error("QQ 登录回调换取 Cookie 失败: " + hopResp.error);
    }
    const parsed = parseSetCookies(hopResp.set_cookies);
    for (const k of Object.keys(parsed)) {
      cookies[k] = parsed[k];
    }
    const loc = (hopResp.headers && hopResp.headers.location) || "";
    if (hopResp.status >= 300 && hopResp.status < 400 && loc.startsWith("http")) {
      nextUrl = loc;
    } else {
      nextUrl = "";
    }
  }
  const pSkey = cookies.p_skey || cookies.skey || "";
  if (pSkey) {
    const gTk = String(gtkHash(pSkey));
    const redirectUri = encodeURIComponent(
      "https://y.qq.com/portal/wx_redirect.html?login_type=1&surl=https://y.qq.com/",
    );
    const authBody =
      "response_type=code&client_id=100497308&redirect_uri=" +
      redirectUri +
      "&scope=get_user_info,get_app_friends&state=state&switch=&from_ptlogin=1&src=1" +
      "&update_auth=1&openapi=1010_1030&g_tk=" +
      gTk +
      "&auth_time=" +
      Date.now() +
      "&ui=979D48F3-6CE2-4E9B-9714-DF8D619F5BF1";
    const r2 = JSON.parse(
      host.httpRequest(
        JSON.stringify({
          url: "https://graph.qq.com/oauth2.0/authorize",
          method: "POST",
          headers: {
            "Content-Type": "application/x-www-form-urlencoded",
            Cookie: formatCookieMap(cookies),
            Referer: "https://graph.qq.com/oauth2.0/show",
            "User-Agent": QQ_UA,
          },
          body: authBody,
          follow_redirects: false,
        }),
      ),
    );
    const loc = (r2.headers && r2.headers.location) || "";
    const codeMatch = loc.match(/[?&]code=([^&]+)/);
    if (codeMatch && codeMatch[1]) {
      try {
        const loginData = postMusicu(
          {
            comm: { g_tk: Number(gTk) || 5381, platform: "yqq", ct: 24, cv: 0 },
            req: {
              module: "QQConnectLogin.LoginServer",
              method: "QQLogin",
              param: { code: codeMatch[1] },
            },
          },
          false,
        );
        const info = loginData && loginData.req && loginData.req.data ? loginData.req.data : null;
        if (info && info.musicid && info.musickey) {
          cookies.uin = String(info.musicid);
          cookies.qm_keyst = String(info.musickey);
          cookies.qqmusic_key = String(info.musickey);
          if (info.encryptUin) cookies.euin = String(info.encryptUin);
        }
      } catch (_e) {}
    }
  }
  if (nickname) {
    cookies.ba_nick = encodeURIComponent(nickname);
  }
  const snapshot = formatCookieMap(cookies);
  if (!snapshot) {
    throw new Error("QQ 扫码授权已完成，但未收到有效登录凭据");
  }
  host.secretSet(snapshot);
  return snapshot;
}

function mapQqTrack(item) {
  if (!item || typeof item !== "object") return null;
  const mid = String(item.mid || item.songmid || "").trim();
  if (!mid) return null;
  const singers = Array.isArray(item.singer) ? item.singer : [];
  const artists = singers
    .map((s) => String((s && (s.name || s.title)) || "").trim())
    .filter((name) => name.length > 0);
  const artistIds = singers
    .map((s) => String((s && (s.mid || s.id)) || "").trim())
    .filter((id) => id.length > 0);
  const albumObj = item.album && typeof item.album === "object" ? item.album : null;
  const albumName = String((albumObj && albumObj.name) || item.albumname || "").trim();
  const albumMid = String((albumObj && albumObj.mid) || item.albummid || "").trim();
  const coverUrl = albumMid
    ? "https://y.gtimg.cn/music/photo_new/T002R300x300M000" + albumMid + ".jpg"
    : null;
  const intervalSec = Number(item.interval || 0);
  const pay = item.pay && typeof item.pay === "object" ? item.pay : null;
  const requiresVip = Boolean(pay && (Number(pay.pay_play) === 1 || Number(pay.payplay) === 1));
  return {
    id: mid,
    provider_id: "qqmusic",
    title: String(item.name || item.title || item.songname || mid),
    artists: artists.length > 0 ? artists : ["未知歌手"],
    artist_ids: artistIds,
    album: albumName,
    album_id: albumMid || null,
    cover_url: coverUrl,
    duration_ms: intervalSec > 0 ? Math.round(intervalSec * 1000) : null,
    is_cloud: false,
    is_podcast: false,
    requires_vip: requiresVip,
  };
}

function fetchQqToplistDetail(topId, num) {
  const data = postMusicu({
    comm: { ct: 24, cv: 0 },
    detail: {
      module: "musicToplist.ToplistInfoServer",
      method: "GetDetail",
      param: { topId: Number(topId) || 26, offset: 0, num: Number(num) || 50 },
    },
  });
  const block = data && data.detail && data.detail.data ? data.detail.data : null;
  const info = block && block.data ? block.data : null;
  const songList = block && Array.isArray(block.songInfoList) ? block.songInfoList : [];
  const tracks = [];
  for (const item of songList) {
    const mapped = mapQqTrack(item);
    if (mapped) tracks.push(mapped);
  }
  const cover =
    info && (info.frontPicUrl || info.mbFrontPicUrl || info.headPicUrl)
      ? String(info.frontPicUrl || info.mbFrontPicUrl || info.headPicUrl).replace(/^http:\/\//i, "https://")
      : null;
  return {
    summary: {
      id: "qqmusic:top:" + topId,
      provider_id: "qqmusic",
      title: String((info && info.title) || "QQ 音乐榜单"),
      cover_url: cover,
      track_count: tracks.length,
      creator_name: "QQ 音乐巅峰榜",
      description: info && info.intro ? String(info.intro).replace(/<[^>]+>/g, " ").trim() : null,
      creator_id: null,
    },
    tracks: tracks,
  };
}

globalThis.bitariaProvider = {
  handshake() {
    return {
      provider_id: "qqmusic",
      display_name: "QQ 音乐",
      protocol_version: 1,
      capabilities: [
        "qr_login",
        "token_login",
        "search",
        "user_playlists",
        "daily_recommend",
        "personal_fm",
        "lrc_lyric",
      ],
    };
  },

  qrCreate() {
    const url =
      "https://ssl.ptlogin2.qq.com/ptqrshow?appid=716027609&e=2&l=M&s=3&d=72&v=4&t=" +
      Math.random() +
      "&daid=383&pt_3rd_aid=100497308";
    const resp = JSON.parse(
      host.httpRequest(
        JSON.stringify({
          url: url,
          method: "GET",
          headers: { Referer: "https://xui.ptlogin2.qq.com/", "User-Agent": QQ_UA },
          response_encoding: "base64",
        }),
      ),
    );
    if (resp.error || resp.status >= 400) {
      throw new Error("获取 QQ 登录二维码失败: " + (resp.error || resp.status));
    }
    const cookies = parseSetCookies(resp.set_cookies);
    const qrsig = cookies.qrsig || "";
    if (!qrsig || !resp.body) {
      throw new Error("QQ 二维码接口未返回有效 qrsig");
    }
    return {
      unikey: qrsig,
      qr_url: "data:image/png;base64," + resp.body,
    };
  },

  qrPoll(req) {
    const qrsig = String((req && req.unikey) || "").trim();
    if (!qrsig) {
      return { status: "expired" };
    }
    const token = hash33(qrsig);
    const url =
      "https://ssl.ptlogin2.qq.com/ptqrlogin?u1=" +
      encodeURIComponent("https://graph.qq.com/oauth2.0/login_jump") +
      "&ptqrtoken=" +
      token +
      "&ptredirect=0&h=1&t=1&g=1&from_ui=1&ptlang=2052&action=0-0-" +
      Date.now() +
      "&js_ver=20102616&js_type=1&pt_uistyle=40&aid=716027609&daid=383&pt_3rd_aid=100497308&";
    const resp = JSON.parse(
      host.httpRequest(
        JSON.stringify({
          url: url,
          method: "GET",
          headers: {
            Referer: "https://xui.ptlogin2.qq.com/",
            Cookie: "qrsig=" + qrsig,
            "User-Agent": QQ_UA,
          },
        }),
      ),
    );
    if (resp.error) {
      throw new Error("轮询 QQ 扫码状态失败: " + resp.error);
    }
    const parts = parsePtuiCb(resp.body);
    if (!parts) {
      throw new Error("无法解析 QQ 扫码轮询响应: " + String(resp.body || "").slice(0, 120));
    }
    const code = parts[0] || "";
    const redirectUrl = parts[2] || "";
    const msg = parts[4] || "";
    const nickname = parts[5] || null;
    if (code === "66") {
      return { status: "waiting_scan" };
    }
    if (code === "67") {
      return { status: "waiting_confirm", nickname: nickname };
    }
    if (code === "65") {
      return { status: "expired" };
    }
    if (code === "0" && redirectUrl) {
      const seedCookies = parseSetCookies(resp.set_cookies);
      const snapshot = exchangeQqConnectSession(redirectUrl, nickname, seedCookies);
      return { status: "authorized", cookie_snapshot: snapshot };
    }
    throw new Error("QQ 扫码返回异常状态(" + code + "): " + (msg || "请重新生成二维码"));
  },

  authStatus() {
    const raw = (host.secretGet() || "").trim();
    if (!raw) {
      return {
        logged_in: false,
        user_id: null,
        nickname: null,
        avatar_url: null,
        vip_type: null,
        vip_icon_url: null,
        vip_label: null,
      };
    }
    const map = parseCookieString(raw);
    const uinStr = extractUin(raw);
    const uinNum = uinStr !== "0" ? Number(uinStr) : null;
    const hasKey = Boolean(map.qm_keyst || map.qqmusic_key || map.p_skey || map.skey || uinNum);
    let nickname = null;
    if (map.ba_nick) {
      try {
        nickname = decodeURIComponent(map.ba_nick);
      } catch (_e) {
        nickname = map.ba_nick;
      }
    }
    let vipType = 0;
    let vipIconUrl = null;
    let vipLabel = null;
    if (hasKey && uinNum && uinNum > 0) {
      try {
        const res = host.httpRequest({
          method: "GET",
          url:
            "https://c.y.qq.com/rsc/fcgi-bin/fcg_get_profile_homepage.fcg" +
            "?format=json&cid=205360838&reqfrom=1&reqtype=0&userid=" +
            encodeURIComponent(String(uinNum)),
          headers: {
            Cookie: raw,
            Referer: "https://y.qq.com/",
            "User-Agent": UA,
          },
        });
        if (res && res.status === 200 && res.body) {
          const parsed = JSON.parse(res.body);
          const creator = parsed && parsed.data && parsed.data.creator;
          if (creator) {
            if (!nickname && creator.nick) nickname = String(creator.nick);
            const icons = Array.isArray(creator.lvinfo) ? creator.lvinfo : [];
            for (let i = 0; i < icons.length; i++) {
              const item = icons[i];
              const rawIcon = item && (item.iconurl || item.icon_url || item.picurl);
              if (typeof rawIcon === "string" && rawIcon.trim()) {
                vipIconUrl = rawIcon.trim().replace(/^http:\/\//i, "https://");
                vipType = 1;
                vipLabel = (item && item.title) || "QQ 音乐会员";
                break;
              }
            }
          }
        }
      } catch (_e) {
        void 0;
      }
    }
    return {
      logged_in: hasKey,
      user_id: Number.isFinite(uinNum) && uinNum > 0 ? uinNum : null,
      nickname: nickname || (uinNum ? "QQ 用户 " + uinNum : "已登录 QQ 音乐"),
      avatar_url: uinNum ? "https://q1.qlogo.cn/g?b=qq&nk=" + uinNum + "&s=100" : null,
      vip_type: vipType,
      vip_icon_url: vipIconUrl,
      vip_label: vipLabel,
    };
  },

  authLogout() {
    host.secretSet("");
    return { ok: true };
  },

  importCookies(req) {
    const raw = String((req && req.cookie_snapshot) || "").trim();
    host.secretSet(raw);
    return { ok: true };
  },

  search(req) {
    if (req.category && req.category !== "track") {
      return { tracks: [], playlists: [], total: 0, has_more: false };
    }
    const limit = Math.max(1, Math.min(30, Number(req.limit) || 20));
    const offset = Math.max(0, Number(req.offset) || 0);
    const pageNum = Math.floor(offset / limit) + 1;
    const cookie = (host.secretGet() || "").trim();
    const uin = extractUin(cookie);
    const data = postMusicu(
      {
        comm: { ct: "19", cv: "1859", uin: uin },
        req_1: {
          module: "music.search.SearchCgiService",
          method: "DoSearchForQQMusicDesktop",
          param: {
            grp: 1,
            num_per_page: limit,
            page_num: pageNum,
            query: String(req.keywords || ""),
            search_type: 0,
          },
        },
      },
      false,
    );
    const songBlock =
      data && data.req_1 && data.req_1.data && data.req_1.data.body && data.req_1.data.body.song
        ? data.req_1.data.body.song
        : null;
    let list = songBlock && Array.isArray(songBlock.list) ? songBlock.list : [];
    let total = 0;
    const meta =
      data && data.req_1 && data.req_1.data && data.req_1.data.meta ? data.req_1.data.meta : null;
    if (meta && Number(meta.sum) > 0) {
      total = Number(meta.sum);
    }
    if (list.length === 0) {
      const fallbackUrl =
        "https://c.y.qq.com/soso/fcgi-bin/client_search_cp?p=" +
        pageNum +
        "&n=" +
        limit +
        "&w=" +
        encodeURIComponent(String(req.keywords || "")) +
        "&format=json";
      const fbRaw = host.httpRequest(
        JSON.stringify({ url: fallbackUrl, method: "GET", headers: qqHeaders() }),
      );
      const fbResp = JSON.parse(fbRaw);
      if (!fbResp.error && fbResp.status < 400) {
        const fbData = JSON.parse(fbResp.body);
        const fbSong = fbData && fbData.data && fbData.data.song ? fbData.data.song : null;
        if (fbSong && Array.isArray(fbSong.list)) {
          list = fbSong.list;
          total = Number(fbSong.totalnum) || list.length;
        }
      }
    }
    const tracks = [];
    for (const item of list) {
      const mapped = mapQqTrack(item);
      if (mapped) tracks.push(mapped);
    }
    if (total <= 0) total = tracks.length;
    return {
      tracks: tracks,
      playlists: [],
      total: total,
      has_more: offset + tracks.length < total,
    };
  },

  userPlaylists(req) {
    const cookie = (host.secretGet() || "").trim();
    const uin = extractUin(cookie);
    if (!cookie || uin === "0") {
      return [];
    }
    const map = parseCookieString(cookie);
    const pSkey = map.p_skey || map.skey || "";
    const gTk = pSkey ? gtkHash(pSkey) : 5381;
    const playlists = [];
    const seen = {};

    const pushPl = (rawId, title, cover, count, creator) => {
      const tid = String(rawId || "").trim();
      if (!tid || tid === "0" || seen[tid]) return;
      seen[tid] = true;
      playlists.push({
        id: "qqmusic:" + tid,
        provider_id: "qqmusic",
        title: String(title || "QQ 音乐歌单").trim(),
        cover_url: cover ? String(cover).replace(/^http:\/\//i, "https://") : null,
        track_count: Math.max(0, Number(count) || 0),
        creator_name: creator ? String(creator) : null,
        description: null,
        creator_id: null,
      });
    };

    try {
      const homeUrl =
        "https://c.y.qq.com/rsc/fcgi-bin/fcg_get_profile_homepage.fcg?loginUin=" +
        encodeURIComponent(uin) +
        "&hostUin=0&format=json&inCharset=utf8&outCharset=utf-8&cid=205360838&userid=" +
        encodeURIComponent(uin) +
        "&reqfrom=1&g_tk=" +
        gTk;
      const homeResp = JSON.parse(
        host.httpRequest(JSON.stringify({ url: homeUrl, method: "GET", headers: qqHeaders() })),
      );
      if (!homeResp.error && homeResp.status < 400) {
        const homeData = JSON.parse(homeResp.body);
        const myMusic =
          homeData && homeData.data && Array.isArray(homeData.data.mymusic)
            ? homeData.data.mymusic
            : [];
        const creator =
          homeData && homeData.data && homeData.data.creator && homeData.data.creator.nick
            ? homeData.data.creator.nick
            : null;
        if (myMusic.length > 0 && myMusic[0] && myMusic[0].id) {
          pushPl(myMusic[0].id, "我喜欢的音乐", myMusic[0].picurl, myMusic[0].num0, creator);
        }
      }
    } catch (_e) {}

    try {
      const createdUrl =
        "https://c.y.qq.com/rsc/fcgi-bin/fcg_user_created_diss?hostUin=0&hostuin=" +
        encodeURIComponent(uin) +
        "&sin=0&size=200&g_tk=" +
        gTk +
        "&loginUin=" +
        encodeURIComponent(uin) +
        "&format=json&inCharset=utf8&outCharset=utf-8";
      const createdResp = JSON.parse(
        host.httpRequest(JSON.stringify({ url: createdUrl, method: "GET", headers: qqHeaders() })),
      );
      if (!createdResp.error && createdResp.status < 400) {
        const createdData = JSON.parse(createdResp.body);
        const hostname = createdData && createdData.data ? createdData.data.hostname : null;
        const disslist =
          createdData && createdData.data && Array.isArray(createdData.data.disslist)
            ? createdData.data.disslist
            : [];
        for (const item of disslist) {
          if (!item || !item.tid || String(item.tid) === "0") continue;
          const isLiked = Number(item.dirid) === 201;
          pushPl(
            item.tid,
            isLiked ? "我喜欢的音乐" : item.diss_name,
            item.diss_cover,
            item.song_cnt,
            hostname,
          );
        }
      }
    } catch (_e) {}

    try {
      const favUrl =
        "https://c.y.qq.com/fav/fcgi-bin/fcg_get_profile_order_asset.fcg?ct=20&cid=205360956&userid=" +
        encodeURIComponent(uin) +
        "&reqtype=3&sin=0&ein=50&g_tk=" +
        gTk +
        "&format=json";
      const favResp = JSON.parse(
        host.httpRequest(JSON.stringify({ url: favUrl, method: "GET", headers: qqHeaders() })),
      );
      if (!favResp.error && favResp.status < 400) {
        const favData = JSON.parse(favResp.body);
        const cdlist =
          favData && favData.data && Array.isArray(favData.data.cdlist) ? favData.data.cdlist : [];
        for (const item of cdlist) {
          if (!item || !item.dissid) continue;
          pushPl(item.dissid, item.dissname, item.logo, item.songnum, item.nickname);
        }
      }
    } catch (_e) {}

    const limit = Math.max(1, Number((req && req.limit) || 100));
    const offset = Math.max(0, Number((req && req.offset) || 0));
    return playlists.slice(offset, offset + limit);
  },

  playlistDetail(req) {
    const rawId = String((req && req.playlist_id) || "").trim();
    const stripped = rawId.replace(/^qqmusic:/i, "").trim();
    if (!stripped) {
      throw new Error("QQ 音乐歌单 ID 不能为空");
    }
    if (stripped.startsWith("top:")) {
      const topId = Number(stripped.slice(4));
      const detail = fetchQqToplistDetail(topId, 60);
      return detail;
    }
    const disstid = stripped;
    const cookie = (host.secretGet() || "").trim();
    const map = parseCookieString(cookie);
    const pSkey = map.p_skey || map.skey || "";
    const gTk = pSkey ? gtkHash(pSkey) : 5381;
    const url =
      "https://c.y.qq.com/qzone/fcg-bin/fcg_ucc_getcdinfo_byids_cp.fcg?type=1&json=1&utf8=1" +
      "&onlysong=0&disstid=" +
      encodeURIComponent(disstid) +
      "&g_tk=" +
      gTk +
      "&format=json&inCharset=utf8&outCharset=utf-8";
    const resp = JSON.parse(
      host.httpRequest(JSON.stringify({ url: url, method: "GET", headers: qqHeaders() })),
    );
    if (resp.error || resp.status >= 400) {
      throw new Error("加载 QQ 音乐歌单失败: " + (resp.error || resp.status));
    }
    const data = JSON.parse(resp.body);
    const cd = data && Array.isArray(data.cdlist) && data.cdlist.length > 0 ? data.cdlist[0] : null;
    if (!cd) {
      throw new Error("QQ 音乐歌单为空或无访问权限");
    }
    const tracks = [];
    const list = Array.isArray(cd.songlist) ? cd.songlist : [];
    for (const item of list) {
      const mapped = mapQqTrack(item);
      if (mapped) tracks.push(mapped);
    }
    return {
      summary: {
        id: "qqmusic:" + disstid,
        provider_id: "qqmusic",
        title: String(cd.dissname || "QQ 音乐歌单"),
        cover_url: cd.logo ? String(cd.logo).replace(/^http:\/\//i, "https://") : null,
        track_count: tracks.length || Number(cd.songnum) || 0,
        creator_name: cd.nickname ? String(cd.nickname) : null,
        description: cd.desc ? String(cd.desc).replace(/<[^>]+>/g, " ").trim() : null,
        creator_id: null,
      },
      tracks: tracks,
    };
  },

  toplists() {
    const data = postMusicu({
      comm: { ct: 24, cv: 0 },
      toplist: {
        module: "musicToplist.ToplistInfoServer",
        method: "GetAll",
        param: {},
      },
    });
    const groups =
      data && data.toplist && data.toplist.data && Array.isArray(data.toplist.data.group)
        ? data.toplist.data.group
        : [];
    const out = [];
    const seen = {};
    for (const grp of groups) {
      const lists = grp && Array.isArray(grp.toplist) ? grp.toplist : [];
      for (const item of lists) {
        if (!item || !item.topId || seen[item.topId]) continue;
        seen[item.topId] = true;
        const pic = item.frontPicUrl || item.mbFrontPicUrl || item.headPicUrl || null;
        out.push({
          id: "qqmusic:top:" + item.topId,
          provider_id: "qqmusic",
          title: String(item.title || "QQ 音乐榜单"),
          cover_url: pic ? String(pic).replace(/^http:\/\//i, "https://") : null,
          track_count: Number(item.totalNum) || 100,
          creator_name: "QQ 音乐巅峰榜",
          description: item.intro ? String(item.intro).replace(/<[^>]+>/g, " ").trim() : null,
          creator_id: null,
        });
      }
    }
    return out;
  },

  recommendPlaylists() {
    const data = postMusicu({
      comm: { ct: 24, cv: 0 },
      recomPlaylist: {
        module: "playlist.HotRecommendServer",
        method: "get_new_hot_recommend",
        param: { cmd: 5, page: 0, size: 24 },
      },
    });
    const grids =
      data &&
      data.recomPlaylist &&
      data.recomPlaylist.data &&
      Array.isArray(data.recomPlaylist.data.grids)
        ? data.recomPlaylist.data.grids
        : [];
    const out = [];
    for (const item of grids) {
      if (!item || !item.id) continue;
      out.push({
        id: "qqmusic:" + item.id,
        provider_id: "qqmusic",
        title: String(item.title || "QQ 音乐推荐歌单"),
        cover_url: item.picurl ? String(item.picurl).replace(/^http:\/\//i, "https://") : null,
        track_count: Number(item.song_cnt) || 30,
        creator_name: item.creator && item.creator.nick ? String(item.creator.nick) : "QQ 音乐",
        description: null,
        creator_id: null,
      });
    }
    return out;
  },

  dailyRecommend() {
    const hot = fetchQqToplistDetail(26, 30);
    return hot.tracks;
  },

  personalFm() {
    const surge = fetchQqToplistDetail(62, 30);
    const list = surge.tracks.slice();
    for (let i = list.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      const tmp = list[i];
      list[i] = list[j];
      list[j] = tmp;
    }
    return list.slice(0, 15);
  },

  resolveStream(req) {
    const mid = String(req.track_id || "").trim();
    if (!mid) {
      throw new Error("QQ 音乐曲目 ID 不能为空");
    }
    const cookie = (host.secretGet() || "").trim();
    const uin = extractUin(cookie);
    const musickey = extractMusicKey(cookie);
    const mediaMid = fetchMediaMid(mid, uin, musickey);
    const tier = String(req.tier || "lossless").toLowerCase();
    const candidates = [];
    if (musickey) {
      if (tier === "hires" || tier === "lossless" || tier === "jymaster" || tier === "sky") {
        candidates.push("F000" + mediaMid + ".flac");
      }
      candidates.push("M800" + mediaMid + ".mp3");
      candidates.push("M500" + mediaMid + ".mp3");
    }
    candidates.push(null);
    candidates.push("C400" + mediaMid + ".m4a");
    if (mediaMid !== mid) {
      candidates.push("C400" + mid + ".m4a");
    }

    let resolved = null;
    for (const filename of candidates) {
      resolved = requestVkey(mid, uin, musickey, filename);
      if (resolved) break;
    }
    if (!resolved) {
      throw new Error("QQ 音乐未返回可播直链（该曲目需要绿钻 VIP 或版权受限）");
    }
    const guessed = inferContainerAndBitrate(resolved.purl);
    return {
      url: resolved.url,
      headers: [
        ["Referer", "https://y.qq.com/"],
        ["User-Agent", QQ_UA],
      ],
      container_hint: guessed.container,
      declared_bitrate_bps: guessed.bitrate,
      size_bytes: null,
      expires_at_unix_ms: Date.now() + 20 * 60 * 1000,
      origin_tag: { kind: "official_original" },
    };
  },

  getLyric(req) {
    const mid = String(req.track_id || "").trim();
    if (!mid) {
      return {
        original_lrc: "",
        translated_lrc: null,
        romanized_lrc: null,
        word_by_word_yrc: null,
        word_translated_lrc: null,
      };
    }
    const url =
      "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid=" +
      encodeURIComponent(mid) +
      "&g_tk=5381&format=json&inCharset=utf8&outCharset=utf-8&nobase64=1";
    const raw = host.httpRequest(
      JSON.stringify({
        url: url,
        method: "GET",
        headers: qqHeaders(),
      }),
    );
    const resp = JSON.parse(raw);
    if (resp.error || resp.status >= 400) {
      return {
        original_lrc: "",
        translated_lrc: null,
        romanized_lrc: null,
        word_by_word_yrc: null,
        word_translated_lrc: null,
      };
    }
    const data = JSON.parse(resp.body);
    return {
      original_lrc: typeof data.lyric === "string" ? data.lyric : "",
      translated_lrc: typeof data.trans === "string" && data.trans.trim() ? data.trans : null,
      romanized_lrc: null,
      word_by_word_yrc: null,
      word_translated_lrc: null,
    };
  },
};
