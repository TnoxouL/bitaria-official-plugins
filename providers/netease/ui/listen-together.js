function escapeHtml(s) {
  return String(s || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}

// Anonymous listeners come from the onlineUser avatarList which only carries
// avatar URLs (no real userId/nickname). Their user_id is a synthetic
// "online_<n>_<i>" placeholder, so profile/invite actions are unavailable.
function isAnonymousListener(u) {
  return !!u && typeof u.user_id === "string" && u.user_id.indexOf("online_") === 0;
}

function parseInvite(raw) {
  const clean = String(raw || "").trim();
  if (!clean) return { roomId: "", inviterId: "" };
  const roomMatch = clean.match(/[?&](?:roomId|room_id|id)=([A-Za-z0-9_-]+)/i);
  const inviterMatch = clean.match(/[?&](?:inviterId|inviterUid|uid)=([0-9]+)/i);
  return {
    roomId: roomMatch ? roomMatch[1] : clean,
    inviterId: inviterMatch ? inviterMatch[1] : "",
  };
}

const HEADPHONE_SVG =
  '<svg viewBox="0 0 24 24" width="12" height="12" fill="none" stroke="currentColor" ' +
  'stroke-width="2" stroke-linecap="round" stroke-linejoin="round">' +
  '<path d="M3 14h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-7a9 9 0 0 1 18 0v7a2 2 0 0 1-2 ' +
  '2h-1a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2h3"/>' +
  "</svg>";

// Deterministic pseudo-random in [0,1) from an integer seed (mulberry32-style).
function orbitRand(seed) {
  let t = (seed + 0x6d2b79f5) >>> 0;
  t = Math.imul(t ^ (t >>> 15), t | 1);
  t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
}

// Distribute N listener avatars evenly across concentric orbit rings around the
// center "me" avatar. Returns percentage-based positions within the stage.
function computeOrbitSlots(count) {
  const slots = [];
  if (count <= 0) return slots;
  const perRing = [8, 14, 20];
  let ring = 0;
  let placed = 0;
  let radius = 17;
  while (placed < count) {
    const capacity = perRing[Math.min(ring, perRing.length - 1)];
    const take = Math.min(capacity, count - placed);
    for (let i = 0; i < take; i++) {
      const angle = (i / take) * Math.PI * 2 + ring * 0.35;
      const jitter = (orbitRand(placed + i) - 0.5) * 3;
      slots.push({
        x: 50 + (radius + jitter) * Math.cos(angle),
        y: 50 + (radius + jitter) * Math.sin(angle) * 0.82,
        size: Math.max(30, 50 - ring * 6),
      });
    }
    placed += take;
    ring++;
    radius += 13;
  }
  return slots;
}

function mount(container, initialHost) {
  let host = initialHost;
  let modeTab = "double";
  let listeners = [];
  let listenersLoading = false;
  let listenerOffset = 0;
  let loadedTrackId = "";
  let selectedListener = null;
  let inviteInput = "";
  let inviterIdInput = "";
  let multiSnap = null;
  let allowStranger = true;
  let multiJoinInput = "";
  let chatRecords = [];
  let chatInput = "";
  let multiBusy = false;
  let pollTimer = null;
  let hbTimer = null;

  function getTrack() {
    const item = host.progress && host.progress.current_item;
    return item && item.source_type === "provider_track" ? item.track : null;
  }

  function loadListeners() {
    const track = getTrack();
    const tid = track ? track.id : "";
    if (!tid) {
      listeners = [];
      loadedTrackId = "";
      render();
      return;
    }
    if (tid === loadedTrackId) return;
    loadedTrackId = tid;
    listenerOffset = 0;
    listenersLoading = true;
    selectedListener = null;
    render();
    host
      .invokeExtension("track.online_listeners", { track_id: tid, offset: listenerOffset })
      .then((res) => {
        listeners = Array.isArray(res && res.listeners) ? res.listeners : [];
      })
      .catch(() => {
        listeners = [];
      })
      .finally(() => {
        listenersLoading = false;
        render();
      });
  }

  function refreshMultiStatus() {
    if (!host.auth || !host.auth.logged_in) {
      multiSnap = null;
      return Promise.resolve();
    }
    return host
      .invokeExtension("listen_together.multi_status", {})
      .then((res) => {
        multiSnap = res || null;
        if (multiSnap && multiSnap.in_room && multiSnap.room_id) {
          return host
            .invokeExtension("listen_together.multi_chat_history", { room_id: multiSnap.room_id })
            .then((page) => {
              chatRecords = Array.isArray(page && page.records) ? page.records : [];
            })
            .catch(() => {});
        } else {
          chatRecords = [];
        }
      })
      .catch(() => {})
      .finally(() => render());
  }

  function startMultiTimers() {
    stopMultiTimers();
    pollTimer = window.setInterval(() => {
      if (modeTab === "multi" && multiSnap && multiSnap.in_room && multiSnap.room_id) {
        void refreshMultiStatus();
      }
    }, 6000);
    hbTimer = window.setInterval(() => {
      if (multiSnap && multiSnap.in_room && multiSnap.room_id) {
        void host
          .invokeExtension("listen_together.multi_heartbeat", { room_id: multiSnap.room_id })
          .catch(() => {});
      }
    }, 12000);
  }

  function stopMultiTimers() {
    if (pollTimer) window.clearInterval(pollTimer);
    if (hbTimer) window.clearInterval(hbTimer);
    pollTimer = null;
    hbTimer = null;
  }

  function renderRadarHtml(t) {
    const track = getTrack();
    const countLabel = host.onlineCountText || (listeners.length > 0 ? listeners.length + "人在听" : "同曲星轨");
    const subtitle = track
      ? escapeHtml(track.title) + " - " + escapeHtml((track.artists || []).join(" / "))
      : "播放网易云歌曲查看实时同听星轨";
    const myAvatar = host.auth && host.auth.avatar_url;
    const myNick = (host.auth && host.auth.nickname) || "我";

    const orbitSlots = computeOrbitSlots(listeners.length);
    const nodesHtml = listeners
      .map((u, idx) => {
        const slot = orbitSlots[idx] || { x: 50, y: 50, size: 40 };
        const tagLine = (u.tags || [])
          .slice(0, 2)
          .map((tg) => '<div class="ncm-orbit-tag">' + escapeHtml(tg) + "</div>")
          .join("");
        const hasName = Boolean(u.nickname && u.nickname.trim());
        const avatarInner = u.avatar_url
          ? '<img src="' + escapeHtml(u.avatar_url) + '" alt="" class="ncm-orbit-img" />'
          : '<div class="ncm-orbit-fallback">' + escapeHtml((u.nickname || "听").slice(0, 1)) + "</div>";
        const badge = u.in_room
          ? '<span class="ncm-hp-badge">' + HEADPHONE_SVG + "</span>"
          : "";
        const nameHtml = hasName
          ? '<div class="ncm-orbit-name">' + escapeHtml(u.nickname) + "</div>"
          : "";
        return (
          '<button type="button" class="ncm-orbit-node" data-listener-idx="' +
          idx +
          '" style="left:' +
          slot.x.toFixed(2) +
          "%;top:" +
          slot.y.toFixed(2) +
          '%">' +
          '<div class="ncm-orbit-avatar-wrap" style="width:' +
          slot.size +
          "px;height:" +
          slot.size +
          'px">' +
          avatarInner +
          badge +
          "</div>" +
          nameHtml +
          tagLine +
          "</button>"
        );
      })
      .join("");

    let selectedCard = "";
    if (selectedListener) {
      const u = selectedListener;
      const tags = (u.tags || []).join(" · ") || "此刻正在和你听同一首歌";
      selectedCard =
        '<div class="ncm-listener-pop">' +
        '<div class="ncm-pop-head">' +
        (u.avatar_url
          ? '<img src="' + escapeHtml(u.avatar_url) + '" alt="" class="ncm-pop-ava" />'
          : '<div class="ncm-pop-ava ncm-pop-ava-fb">' + escapeHtml((u.nickname || "听").slice(0, 1)) + "</div>") +
        '<div class="ncm-pop-meta">' +
        (u.nickname && u.nickname.trim()
          ? '<div class="ncm-pop-nick">' + escapeHtml(u.nickname) + "</div>"
          : "") +
        '<div class="ncm-pop-desc">' +
        escapeHtml(tags) +
        "</div>" +
        "</div>" +
        '<button type="button" class="ncm-icon-btn" data-action="close-pop">✕</button>' +
        "</div>" +
        '<div class="ncm-pop-actions">' +
        (isAnonymousListener(u)
          ? '<span class="ncm-pop-desc">此刻正在听这首歌的匿名听友</span>'
          : '<button type="button" class="ncm-btn-sub" data-action="open-profile">查看主页</button>' +
            (u.room_id
              ? '<button type="button" class="ncm-btn-pri" data-action="join-listener-room">加入 Ta 的一起听</button>'
              : '<button type="button" class="ncm-btn-pri" data-action="invite-listener">邀请一起听</button>')) +
        "</div>" +
        "</div>";
    }

    const emptyHint =
      !listenersLoading && listeners.length === 0
        ? '<div class="ncm-radar-empty">' +
          (host.auth && host.auth.logged_in
            ? "当前曲目暂无同听听友，可在右侧发起一起听"
            : "登录网易云账号后可查看此刻同听这首歌的听友") +
          "</div>"
        : "";

    return (
      '<div class="ncm-card ncm-radar-card">' +
      '<div class="ncm-radar-top">' +
      '<div><div class="ncm-radar-title">' +
      escapeHtml(countLabel) +
      '</div><div class="ncm-radar-sub">' +
      subtitle +
      "</div></div>" +
      "</div>" +
      '<div class="ncm-orbit-stage">' +
      '<div class="ncm-ring ncm-ring-1"></div>' +
      '<div class="ncm-ring ncm-ring-2"></div>' +
      '<div class="ncm-ring ncm-ring-3"></div>' +
      '<div class="ncm-center-me">' +
      '<div class="ncm-center-ava-wrap">' +
      (myAvatar
        ? '<img src="' + escapeHtml(myAvatar) + '" alt="" class="ncm-orbit-img" />'
        : '<div class="ncm-orbit-fallback">' + escapeHtml(myNick.slice(0, 1)) + "</div>") +
      '<span class="ncm-hp-badge ncm-hp-me">' +
      HEADPHONE_SVG +
      "</span>" +
      "</div>" +
      "</div>" +
      nodesHtml +
      selectedCard +
      "</div>" +
      emptyHint +
      "</div>"
    );
  }

  function renderCollabHtml() {
    const s = host.session;
    const loggedIn = Boolean(host.auth && host.auth.logged_in);
    const tabsHtml =
      '<div class="ncm-seg">' +
      '<button type="button" class="ncm-seg-btn' +
      (modeTab === "double" ? " active" : "") +
      '" data-tab="double">双人一起听</button>' +
      '<button type="button" class="ncm-seg-btn' +
      (modeTab === "multi" ? " active" : "") +
      '" data-tab="multi">多人一起听</button>' +
      "</div>";

    if (modeTab === "double") {
      const partner =
        (s.users || []).find((u) => String((host.auth && host.auth.user_id) || "") !== u.user_id) ||
        (s.users || [])[1] ||
        null;
      const inRoom = s.activeRoomId !== null;
      const roomBody = inRoom
        ? '<div class="ncm-status-row"><span class="ncm-dot on"></span><span>房间 #' +
          escapeHtml(s.activeRoomId) +
          " · " +
          Math.max(1, (s.users || []).length) +
          "人同步中</span>" +
          '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="refresh-double">刷新</button></div>' +
          '<div class="ncm-pair">' +
          '<div class="ncm-pair-item">' +
          (host.auth && host.auth.avatar_url
            ? '<img src="' + escapeHtml(host.auth.avatar_url) + '" class="ncm-pair-ava" />'
            : '<div class="ncm-pair-ava ncm-pop-ava-fb">我</div>') +
          "<span>" +
          escapeHtml((host.auth && host.auth.nickname) || "我") +
          "</span></div>" +
          '<div class="ncm-pair-mid">' +
          HEADPHONE_SVG +
          "<span>已同步 " +
          (s.syncCount || 0) +
          " 次</span></div>" +
          '<div class="ncm-pair-item">' +
          (partner && partner.avatar_url
            ? '<img src="' + escapeHtml(partner.avatar_url) + '" class="ncm-pair-ava" />'
            : '<div class="ncm-pair-ava ncm-pair-empty">+</div>') +
          "<span>" +
          escapeHtml(partner ? partner.nickname : "等待好友") +
          "</span></div></div>" +
          (s.shareUrl
            ? '<button type="button" class="ncm-btn-pri ncm-full" data-action="copy-double">复制官方一起听邀请链接</button>'
            : "") +
          '<div class="ncm-grid-3">' +
          '<button type="button" class="ncm-btn-sub" data-action="push-queue">推送队列</button>' +
          '<button type="button" class="ncm-btn-sub" data-action="pull-queue">拉取队列' +
          (s.syncPlaylist ? " (" + s.syncPlaylist.song_ids.length + ")" : "") +
          "</button>" +
          '<button type="button" class="ncm-btn-danger" data-action="end-double">结束</button>' +
          "</div>"
        : '<div class="ncm-status-row"><span class="ncm-dot"></span><span>官方互通 · 实时同步进度与切歌</span></div>' +
          '<button type="button" class="ncm-btn-pri ncm-full"' +
          (s.loading || !loggedIn ? " disabled" : "") +
          ' data-action="create-double">' +
          (loggedIn ? "发起双人一起听房间" : "请先登录网易云账号") +
          "</button>";

      return (
        '<div class="ncm-collab">' +
        '<div class="ncm-card ncm-side-card">' +
        tabsHtml +
        '<div class="ncm-section">' +
        roomBody +
        "</div></div>" +
        '<div class="ncm-card ncm-side-card">' +
        '<div class="ncm-side-title">通过链接或房间号加入</div>' +
        '<input type="text" class="ncm-input" data-field="invite" value="' +
        escapeHtml(inviteInput) +
        '" placeholder="粘贴网易云一起听分享链接或 roomId..." />' +
        '<input type="text" class="ncm-input" data-field="inviter" value="' +
        escapeHtml(inviterIdInput) +
        '" placeholder="可选：邀请人 ID（链接已含时自动提取）" />' +
        '<button type="button" class="ncm-btn-sub ncm-full"' +
        (s.loading || !loggedIn || !inviteInput.trim() ? " disabled" : "") +
        ' data-action="join-double">校验并加入房间</button>' +
        "</div></div>"
      );
    }

    const activeMulti = multiSnap && multiSnap.in_room && multiSnap.room_id;
    const multiUsersHtml = activeMulti
      ? (multiSnap.users || [])
          .map(
            (u) =>
              '<span class="ncm-chip">' +
              (u.avatar_url
                ? '<img src="' + escapeHtml(u.avatar_url) + '" class="ncm-chip-ava" />'
                : "") +
              escapeHtml(u.nickname || "听友") +
              "</span>",
          )
          .join("")
      : "";
    const multiBody = activeMulti
      ? '<div class="ncm-status-row"><span class="ncm-dot on"></span><span>多人房间 #' +
        escapeHtml(multiSnap.room_id) +
        " · " +
        Math.max(1, multiSnap.online_count || 1) +
        " 人在线</span>" +
        '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="refresh-multi">刷新</button></div>' +
        '<div class="ncm-chips">' +
        multiUsersHtml +
        "</div>" +
        (multiSnap.share_url
          ? '<button type="button" class="ncm-btn-pri ncm-full" data-action="copy-multi">复制多人分享链接</button>'
          : "") +
        '<div class="ncm-grid-4">' +
        '<button type="button" class="ncm-btn-sub" data-action="multi-op" data-op="1">推当前歌</button>' +
        '<button type="button" class="ncm-btn-sub" data-action="multi-op" data-op="3">点赞</button>' +
        '<button type="button" class="ncm-btn-sub" data-action="multi-op" data-op="4">下一首</button>' +
        '<button type="button" class="ncm-btn-danger" data-action="exit-multi">离开</button>' +
        "</div>"
      : '<label class="ncm-check"><input type="checkbox" data-field="allow-stranger"' +
        (allowStranger ? " checked" : "") +
        " /><span>允许同曲陌生人匹配加入（开放房间）</span></label>" +
        '<button type="button" class="ncm-btn-pri ncm-full"' +
        (multiBusy || !loggedIn ? " disabled" : "") +
        ' data-action="create-multi">' +
        (loggedIn ? "以当前曲目发起多人一起听" : "请先登录网易云账号") +
        "</button>";

    const chatHtml = activeMulti
      ? '<div class="ncm-card ncm-side-card"><div class="ncm-side-title">房间聊天</div>' +
        '<div class="ncm-chat-list">' +
        (chatRecords.length === 0
          ? '<div class="ncm-chat-empty">暂无聊天消息</div>'
          : chatRecords
              .map(
                (m) =>
                  '<div class="ncm-chat-row"><b>' +
                  escapeHtml(m.nickname || m.user_id) +
                  "：</b>" +
                  escapeHtml(m.text) +
                  "</div>",
              )
              .join("")) +
        "</div>" +
        '<div class="ncm-chat-bar">' +
        '<input type="text" class="ncm-input" data-field="chat" value="' +
        escapeHtml(chatInput) +
        '" placeholder="说点什么..." />' +
        '<button type="button" class="ncm-btn-pri ncm-btn-sm" data-action="send-chat">发送</button>' +
        "</div></div>"
      : "";

    return (
      '<div class="ncm-collab">' +
      '<div class="ncm-card ncm-side-card">' +
      tabsHtml +
      '<div class="ncm-section">' +
      multiBody +
      "</div></div>" +
      chatHtml +
      '<div class="ncm-card ncm-side-card">' +
      '<div class="ncm-side-title">加入多人一起听房间</div>' +
      '<input type="text" class="ncm-input" data-field="multi-join" value="' +
      escapeHtml(multiJoinInput) +
      '" placeholder="粘贴 multishare 分享链接或房间号..." />' +
      '<button type="button" class="ncm-btn-sub ncm-full"' +
      (multiBusy || !loggedIn || !multiJoinInput.trim() ? " disabled" : "") +
      ' data-action="join-multi">加入多人房间</button>' +
      "</div></div>"
    );
  }

  function render() {
    const isLight = Boolean(host.isLight);
    const activeEl = document.activeElement;
    const focusedField = activeEl && activeEl.getAttribute ? activeEl.getAttribute("data-field") : null;
    const selStart = activeEl && typeof activeEl.selectionStart === "number" ? activeEl.selectionStart : null;

    container.innerHTML =
      "<style>" +
      ".ncm-lt{display:grid;grid-template-columns:minmax(0,1.25fr) minmax(300px,0.85fr);gap:16px;heigh" +
      "t:100%;min-height:0;overflow:auto;padding:4px 4px 12px;font-size:12px;" +
      "--c-card:" +
      (isLight ? "rgba(0,0,0,0.025)" : "rgba(255,255,255,0.03)") +
      ";--c-bd:" +
      (isLight ? "rgba(0,0,0,0.07)" : "rgba(255,255,255,0.08)") +
      ";--c-tx:" +
      (isLight ? "#18181b" : "#f4f4f5") +
      ";--c-mu:" +
      (isLight ? "#71717a" : "#a1a1aa") +
      ";--c-sub:" +
      (isLight ? "rgba(0,0,0,0.045)" : "rgba(255,255,255,0.06)") +
      ";--c-subh:" +
      (isLight ? "rgba(0,0,0,0.09)" : "rgba(255,255,255,0.12)") +
      ";--c-inp:" +
      (isLight ? "rgba(255,255,255,0.9)" : "rgba(255,255,255,0.05)") +
      ";--c-pop:" +
      (isLight ? "rgba(255,255,255,0.96)" : "rgba(24,24,27,0.96)") +
      ";--c-ring:" +
      (isLight ? "rgba(0,0,0,0.065)" : "rgba(255,255,255,0.075)") +
      ";color:var(--c-tx)}" +
      "@media(max-width:980px){.ncm-lt{grid-template-columns:1fr}}" +
      ".ncm-card{background:var(--c-card);border:1px solid var(--c-bd);border-radius:20px;padding:18px}" +
      ".ncm-radar-card{display:flex;flex-direction:column;min-height:460px;position:relative;overflow:hidden}" +
      ".ncm-radar-top{display:flex;align-items:flex-start;justify-content:space-between;gap:12px;z-index:2}" +
      ".ncm-radar-title{font-size:20px;font-weight:700;letter-spacing:-0.02em;color:var(--c-tx)}" +
      ".ncm-radar-sub{font-size:12px;color:var(--c-mu);margin-top:3px}" +
      ".ncm-orbit-stage{position:relative;flex:1;min-height:360px;margin-top:8px;overflow-y:auto;overflow-x:hidden}" +
      ".ncm-ring{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);border-radius:9999p" +
      "x;border:1px solid var(--c-ring);pointer-events:none}" +
      ".ncm-ring-1{width:170px;height:170px}.ncm-ring-2{width:295px;height:295px}.ncm-ring-3{width:420" +
      "px;height:420px}" +
      ".ncm-center-me{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);z-index:3}" +
      ".ncm-center-ava-wrap{position:relative;width:68px;height:68px;border-radius:9999px;padding:2px;" +
      "background:var(--c-pop);box-shadow:0 6px 20px rgba(0,0,0,0.14)}" +
      ".ncm-orbit-img,.ncm-orbit-fallback{width:100%;height:100%;border-radius:9999px;object-fit:cover" +
      ";display:flex;align-items:center;justify-content:center;background:var(--c-sub);color:var(--c-t" +
      "x);font-weight:600}" +
      ".ncm-hp-badge{position:absolute;left:-4px;top:-4px;width:22px;height:22px;border-radius:9999px;" +
      "background:#fff;color:#3f3f46;display:flex;align-items:center;justify-content:center;box-shadow" +
      ":0 2px 8px rgba(0,0,0,0.18)}" +
      ".ncm-hp-me{width:24px;height:24px}" +
      ".ncm-orbit-node{position:absolute;transform:translate(-50%,-50%);display:flex;flex-direction:co" +
      "lumn;align-items:center;gap:3px;background:transparent;border:none;cursor:pointer;z-index:4;tra" +
      "nsition:transform .2s ease;max-width:116px}" +
      ".ncm-orbit-node:hover{transform:translate(-50%,-50%) scale(1.07)}" +
      ".ncm-orbit-avatar-wrap{position:relative;border-radius:9999px;padding:2px;background:var(--c-po" +
      "p);box-shadow:0 4px 12px rgba(0,0,0,0.1)}" +
      ".ncm-orbit-name{font-size:11px;font-weight:500;color:var(--c-tx);max-width:100%;overflow:hidden" +
      ";text-overflow:ellipsis;white-space:nowrap}" +
      ".ncm-orbit-tag{font-size:10px;color:var(--c-mu);max-width:100%;overflow:hidden;text-overflow:el" +
      "lipsis;white-space:nowrap;line-height:1.25}" +
      ".ncm-radar-empty{text-align:center;font-size:11px;color:var(--c-mu);padding-top:6px}" +
      ".ncm-listener-pop{position:absolute;left:50%;bottom:12px;transform:translateX(-50%);width:276px" +
      ";background:var(--c-pop);border:1px solid var(--c-bd);border-radius:16px;padding:12px;box-shado" +
      "w:0 12px 30px rgba(0,0,0,0.18);z-index:10;backdrop-filter:blur(16px)}" +
      ".ncm-pop-head{display:flex;align-items:center;gap:10px}" +
      ".ncm-pop-ava{width:40px;height:40px;border-radius:9999px;object-fit:cover;flex-shrink:0}" +
      ".ncm-pop-ava-fb{display:flex;align-items:center;justify-content:center;background:var(--c-sub);" +
      "font-weight:600}" +
      ".ncm-pop-meta{min-width:0;flex:1}.ncm-pop-nick{font-size:12.5px;font-weight:600;color:var(--c-t" +
      "x);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}" +
      ".ncm-pop-desc{font-size:11px;color:var(--c-mu);margin-top:2px}" +
      ".ncm-pop-actions{display:flex;gap:8px;margin-top:10px}.ncm-pop-actions button{flex:1}" +
      ".ncm-icon-btn{background:transparent;border:none;color:var(--c-mu);cursor:pointer;padding:4px}" +
      ".ncm-collab{display:flex;flex-direction:column;gap:14px}" +
      ".ncm-side-card{display:flex;flex-direction:column;gap:12px}" +
      ".ncm-side-title{font-size:13px;font-weight:600;color:var(--c-tx)}" +
      ".ncm-seg{display:inline-flex;align-self:flex-start;gap:4px;padding:3px;border-radius:9999px;bac" +
      "kground:var(--c-sub)}" +
      ".ncm-seg-btn{border:none;background:transparent;color:var(--c-mu);padding:5px 12px;border-radiu" +
      "s:9999px;font-size:11px;font-weight:500;cursor:pointer;transition:all .15s}" +
      ".ncm-seg-btn.active{background:var(--ba-accent);color:var(--ba-accent-contrast,#fff)}" +
      ".ncm-section{display:flex;flex-direction:column;gap:10px}" +
      ".ncm-status-row{display:flex;align-items:center;gap:8px;font-size:11.5px;color:var(--c-mu)}" +
      ".ncm-status-row button{margin-left:auto}" +
      ".ncm-dot{width:7px;height:7px;border-radius:9999px;background:var(--c-mu);opacity:.5;flex-shrink:0}" +
      ".ncm-dot.on{background:#10b981;opacity:1}" +
      ".ncm-pair{display:flex;align-items:center;justify-content:center;gap:18px;padding:8px 0}" +
      ".ncm-pair-item{display:flex;flex-direction:column;align-items:center;gap:5px;font-size:11px;color:var(--c-mu)}" +
      ".ncm-pair-ava{width:44px;height:44px;border-radius:9999px;object-fit:cover}" +
      ".ncm-pair-empty{display:flex;align-items:center;justify-content:center;border:1px dashed var(--" +
      "c-bd);color:var(--c-mu)}" +
      ".ncm-pair-mid{display:flex;flex-direction:column;align-items:center;gap:3px;font-size:10px;color:var(--c-mu)}" +
      ".ncm-btn-pri{border:none;border-radius:9999px;padding:8px 14px;background:var(--ba-accent);colo" +
      "r:var(--ba-accent-contrast,#fff);font-size:11.5px;font-weight:500;cursor:pointer;transition:opa" +
      "city .15s}" +
      ".ncm-btn-pri:disabled,.ncm-btn-sub:disabled{opacity:.42;cursor:not-allowed}" +
      ".ncm-btn-sub{border:none;border-radius:12px;padding:7px 12px;background:var(--c-sub);color:var(" +
      "--c-tx);font-size:11px;font-weight:500;cursor:pointer;transition:background .15s}" +
      ".ncm-btn-sub:hover:not(:disabled){background:var(--c-subh)}" +
      ".ncm-btn-danger{border:none;border-radius:12px;padding:7px 12px;background:rgba(244,63,94,0.12)" +
      ";color:#f43f5e;font-size:11px;font-weight:500;cursor:pointer}" +
      ".ncm-btn-sm{padding:4px 10px;border-radius:9999px;font-size:11px}" +
      ".ncm-full{width:100%}.ncm-grid-3{display:grid;grid-template-columns:repeat(3,1fr);gap:8px}" +
      ".ncm-grid-4{display:grid;grid-template-columns:repeat(4,1fr);gap:6px}" +
      ".ncm-input{width:100%;border-radius:12px;border:1px solid var(--c-bd);background:var(--c-inp);c" +
      "olor:var(--c-tx);padding:8px 11px;font-size:11.5px;outline:none;box-sizing:border-box}" +
      ".ncm-chips{display:flex;flex-wrap:wrap;gap:6px}.ncm-chip{display:inline-flex;align-items:center" +
      ";gap:5px;padding:3px 9px;border-radius:9999px;background:var(--c-sub);font-size:11px}" +
      ".ncm-chip-ava{width:18px;height:18px;border-radius:9999px;object-fit:cover}" +
      ".ncm-check{display:flex;align-items:center;gap:7px;font-size:11px;color:var(--c-mu);cursor:pointer}" +
      ".ncm-chat-list{max-height:150px;overflow-y:auto;display:flex;flex-direction:column;gap:6px}" +
      ".ncm-chat-empty{text-align:center;color:var(--c-mu);padding:14px 0;font-size:11px}" +
      ".ncm-chat-row{font-size:11.5px;line-height:1.45;color:var(--c-mu)}.ncm-chat-row b{color:var(--c" +
      "-tx);font-weight:500}" +
      ".ncm-chat-bar{display:flex;gap:8px;align-items:center}" +
      "</style>" +
      '<div class="ncm-lt">' +
      renderRadarHtml() +
      renderCollabHtml() +
      "</div>";

    if (focusedField) {
      const nextInput = container.querySelector('[data-field="' + focusedField + '"]');
      if (nextInput) {
        nextInput.focus();
        if (selStart !== null && nextInput.setSelectionRange) {
          nextInput.setSelectionRange(selStart, selStart);
        }
      }
    }
  }

  function onInput(e) {
    const field = e.target && e.target.getAttribute ? e.target.getAttribute("data-field") : null;
    if (!field) return;
    if (field === "invite") {
      inviteInput = e.target.value;
      const btn = container.querySelector('[data-action="join-double"]');
      if (btn) btn.disabled = host.session.loading || !(host.auth && host.auth.logged_in) || !inviteInput.trim();
    } else if (field === "inviter") {
      inviterIdInput = e.target.value;
    } else if (field === "multi-join") {
      multiJoinInput = e.target.value;
      const btn = container.querySelector('[data-action="join-multi"]');
      if (btn) btn.disabled = multiBusy || !(host.auth && host.auth.logged_in) || !multiJoinInput.trim();
    } else if (field === "chat") {
      chatInput = e.target.value;
    } else if (field === "allow-stranger") {
      allowStranger = Boolean(e.target.checked);
    }
  }

  function onKeyDown(e) {
    if (e.key === "Enter" && e.target && e.target.getAttribute("data-field") === "chat") {
      e.preventDefault();
      void sendMultiChat();
    }
  }

  function sendMultiChat() {
    const text = chatInput.trim();
    if (!text || !multiSnap || !multiSnap.room_id) return Promise.resolve();
    chatInput = "";
    return host
      .invokeExtension("listen_together.multi_chat_send", { room_id: multiSnap.room_id, text })
      .then(() => refreshMultiStatus())
      .catch((err) => host.onNotice("发送消息失败：" + String(err)));
  }

  function inviteListener(u) {
    if (!(host.auth && host.auth.logged_in)) {
      host.onNotice("请先登录网易云账号后再邀请听友一起听");
      return;
    }
    const track = getTrack();
    if (!track) {
      host.onNotice("请先播放一首网易云歌曲再邀请听友");
      return;
    }
    // Mirror the official mobile flow: create a listen-together room that
    // directly invites this listener (inviteUids). The invited user receives an
    // invite notification on their NetEase Cloud Music client and can accept to
    // join — no share link involved.
    multiBusy = true;
    render();
    void host
      .invokeExtension("listen_together.multi_create", {
        song_id: track.id,
        allow_stranger: false,
        invite_uids: [u.user_id],
      })
      .then(() => {
        void refreshMultiStatus();
        host.onNotice(
          "已向 " +
            (u.nickname || "听友") +
            " 发出一起听邀请，Ta 的网易云会弹出邀请通知，同意即可一起听",
        );
      })
      .catch((err) => host.onNotice("邀请失败：" + String(err)))
      .finally(() => {
        multiBusy = false;
        render();
      });
  }

  function onClick(e) {
    const tabBtn = e.target.closest ? e.target.closest("[data-tab]") : null;
    if (tabBtn) {
      modeTab = tabBtn.getAttribute("data-tab") === "multi" ? "multi" : "double";
      if (modeTab === "multi") {
        void refreshMultiStatus();
      }
      render();
      return;
    }
    const nodeBtn = e.target.closest ? e.target.closest("[data-listener-idx]") : null;
    if (nodeBtn) {
      const idx = Number(nodeBtn.getAttribute("data-listener-idx"));
      selectedListener = listeners[idx] || null;
      render();
      return;
    }
    const actBtn = e.target.closest ? e.target.closest("[data-action]") : null;
    if (!actBtn) return;
    const act = actBtn.getAttribute("data-action");
    if (act === "close-pop") {
      selectedListener = null;
      render();
    } else if (act === "open-profile" && selectedListener) {
      host.openUserProfile(selectedListener.user_id, {
        nickname: selectedListener.nickname,
        avatar_url: selectedListener.avatar_url || null,
      });
    } else if (act === "join-listener-room" && selectedListener && selectedListener.room_id) {
      void host.session.joinRoom(selectedListener.room_id, selectedListener.user_id);
      selectedListener = null;
      render();
    } else if (act === "invite-listener" && selectedListener) {
      inviteListener(selectedListener);
    } else if (act === "create-double") {
      void host.session.createRoom();
    } else if (act === "refresh-double") {
      void host.session.refreshStatus();
    } else if (act === "copy-double" && host.session.shareUrl) {
      void navigator.clipboard
        .writeText(host.session.shareUrl)
        .then(() => host.onNotice("已复制网易云一起听邀请链接"))
        .catch(() => host.onNotice("复制失败"));
    } else if (act === "push-queue") {
      void host.session.syncCurrentQueue();
    } else if (act === "pull-queue") {
      void host.session.pullRoomQueue();
    } else if (act === "end-double") {
      void host.session.endRoom();
    } else if (act === "join-double") {
      void host.session.joinRoom(inviteInput, inviterIdInput).then((ok) => {
        if (ok) {
          inviteInput = "";
          inviterIdInput = "";
          render();
        }
      });
    } else if (act === "refresh-multi") {
      void refreshMultiStatus();
    } else if (act === "create-multi") {
      const tr = getTrack();
      if (!tr) {
        host.onNotice("请先播放一首网易云歌曲");
        return;
      }
      multiBusy = true;
      render();
      void host
        .invokeExtension("listen_together.multi_create", {
          song_id: tr.id,
          allow_stranger: allowStranger,
        })
        .then((res) => {
          multiSnap = res || null;
          host.onNotice("已创建多人一起听房间");
        })
        .catch((err) => host.onNotice("创建多人房间失败：" + String(err)))
        .finally(() => {
          multiBusy = false;
          render();
        });
    } else if (act === "join-multi") {
      const parsed = parseInvite(multiJoinInput);
      if (!parsed.roomId) return;
      multiBusy = true;
      render();
      void host
        .invokeExtension("listen_together.multi_join", {
          room_id: parsed.roomId,
          inviter_uid: parsed.inviterId,
        })
        .then((res) => {
          multiSnap = res || null;
          multiJoinInput = "";
          host.onNotice("已加入多人一起听房间");
        })
        .catch((err) => host.onNotice("加入多人房间失败：" + String(err)))
        .finally(() => {
          multiBusy = false;
          render();
        });
    } else if (act === "copy-multi" && multiSnap && multiSnap.share_url) {
      void navigator.clipboard
        .writeText(multiSnap.share_url)
        .then(() => host.onNotice("已复制多人一起听分享链接"))
        .catch(() => host.onNotice("复制失败"));
    } else if (act === "multi-op" && multiSnap && multiSnap.room_id) {
      const op = Number(actBtn.getAttribute("data-op") || "0");
      const tr = getTrack();
      const songId = op === 1 ? (tr ? tr.id : "") : multiSnap.song_id || (tr ? tr.id : "");
      if (!songId) return;
      void host
        .invokeExtension("listen_together.multi_operate", {
          room_id: multiSnap.room_id,
          song_id: songId,
          biz_id: op === 1 ? "0" : multiSnap.song_biz_id || "0",
          operate: op,
        })
        .then(() => refreshMultiStatus())
        .catch((err) => host.onNotice("操作失败：" + String(err)));
    } else if (act === "exit-multi" && multiSnap && multiSnap.room_id) {
      void host
        .invokeExtension("listen_together.multi_exit", { room_id: multiSnap.room_id })
        .then(() => {
          multiSnap = null;
          chatRecords = [];
          host.onNotice("已离开多人一起听房间");
          render();
        })
        .catch((err) => host.onNotice("离开失败：" + String(err)));
    } else if (act === "send-chat") {
      void sendMultiChat();
    }
  }

  container.addEventListener("click", onClick);
  container.addEventListener("input", onInput);
  container.addEventListener("keydown", onKeyDown);
  startMultiTimers();
  loadListeners();
  render();

  return {
    update(nextHost) {
      const prevTrack = getTrack();
      host = nextHost;
      const nextTrack = getTrack();
      if ((nextTrack ? nextTrack.id : "") !== (prevTrack ? prevTrack.id : "")) {
        loadListeners();
      } else {
        render();
      }
    },
    unmount() {
      stopMultiTimers();
      container.removeEventListener("click", onClick);
      container.removeEventListener("input", onInput);
      container.removeEventListener("keydown", onKeyDown);
    },
  };
}

module.exports = { mount };
