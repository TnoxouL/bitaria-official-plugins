function escapeHtml(s) {
  return String(s || "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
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
  '<path d="M3 14h3a2 2 0 0 1 2 2v3a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-7a9 9 0 0 1 18 0v7' +
  'a2 2 0 0 1-2 2h-1a2 2 0 0 1-2-2v-3a2 2 0 0 1 2-2h3"/></svg>';

const ORBIT_SLOTS = [
  { x: 50, y: 14, size: 50 },
  { x: 28, y: 24, size: 46 },
  { x: 72, y: 24, size: 48 },
  { x: 18, y: 47, size: 44 },
  { x: 82, y: 47, size: 48 },
  { x: 25, y: 72, size: 46 },
  { x: 75, y: 72, size: 46 },
  { x: 50, y: 86, size: 44 },
  { x: 37, y: 36, size: 42 },
  { x: 64, y: 36, size: 42 },
  { x: 36, y: 63, size: 42 },
  { x: 64, y: 63, size: 42 },
  { x: 11, y: 30, size: 38 },
  { x: 89, y: 30, size: 38 },
  { x: 12, y: 66, size: 38 },
  { x: 88, y: 66, size: 38 },
];

function mount(container, initialHost) {
  let host = initialHost;
  let activeTab = initialHost.initialTab || "radar";
  let listeners = [];
  let listenersLoading = false;
  let loadedTrackId = "";
  let selectedListener = null;
  let friends = [];
  let friendsLoading = false;
  let friendsLoaded = false;
  let invitingUid = "";
  let doubleMatching = false;
  let multiMatching = false;
  let multiSnap = null;
  let multiBusy = false;
  let chatRecords = [];
  let chatInput = "";
  let joinModalOpen = false;
  let joinInput = "";
  let pollTimer = null;
  let hbTimer = null;

  function getTrack() {
    const item = host.progress && host.progress.current_item;
    return item && item.source_type === "provider_track" ? item.track : null;
  }

  function loadListeners(force) {
    const track = getTrack();
    const tid = track ? track.id : "";
    if (!tid) {
      listeners = [];
      loadedTrackId = "";
      render();
      return;
    }
    if (!force && tid === loadedTrackId) return;
    loadedTrackId = tid;
    listenersLoading = true;
    selectedListener = null;
    render();
    host
      .invokeExtension("track.online_listeners", { track_id: tid, offset: 0 })
      .then((res) => {
        listeners = Array.isArray(res && res.listeners) ? res.listeners.slice(0, 16) : [];
      })
      .catch(() => {
        listeners = [];
      })
      .finally(() => {
        listenersLoading = false;
        render();
      });
  }

  function loadFriends(force) {
    if (!host.auth || !host.auth.logged_in) {
      friends = [];
      friendsLoaded = false;
      return;
    }
    if (!force && (friendsLoaded || friendsLoading)) return;
    friendsLoading = true;
    render();
    host
      .invokeExtension("listen_together.mutual_follows", {})
      .then((res) => {
        friends = Array.isArray(res && res.friends) ? res.friends : [];
        friendsLoaded = true;
      })
      .catch(() => {
        friends = [];
      })
      .finally(() => {
        friendsLoading = false;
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
          multiMatching = false;
          return host
            .invokeExtension("listen_together.multi_chat_history", { room_id: multiSnap.room_id })
            .then((page) => {
              chatRecords = Array.isArray(page && page.records) ? page.records : [];
            })
            .catch(() => {});
        }
        chatRecords = [];
      })
      .catch(() => {})
      .finally(() => render());
  }

  function startTimers() {
    stopTimers();
    pollTimer = window.setInterval(() => {
      if (activeTab === "multi" && (multiMatching || (multiSnap && multiSnap.in_room))) {
        void refreshMultiStatus();
      }
      if (activeTab === "double" && doubleMatching) {
        void host.session.refreshStatus();
      }
    }, 5000);
    hbTimer = window.setInterval(() => {
      if (multiSnap && multiSnap.in_room && multiSnap.room_id) {
        void host
          .invokeExtension("listen_together.multi_heartbeat", { room_id: multiSnap.room_id })
          .catch(() => {});
      }
    }, 12000);
  }

  function stopTimers() {
    if (pollTimer) window.clearInterval(pollTimer);
    if (hbTimer) window.clearInterval(hbTimer);
    pollTimer = null;
    hbTimer = null;
  }

  function inviteUserDirect(uid, nickname) {
    const tr = getTrack();
    if (!tr) {
      host.onNotice("请先播放一首网易云歌曲再发起一起听");
      return;
    }
    invitingUid = uid;
    render();
    void host
      .invokeExtension("listen_together.multi_create", {
        song_id: tr.id,
        allow_stranger: false,
        invite_uids: [uid],
      })
      .then((res) => {
        multiSnap = res || null;
        host.onNotice("已向 " + (nickname || "好友") + " 发起一起听邀请");
      })
      .catch((err) => host.onNotice("邀请失败：" + String(err)))
      .finally(() => {
        invitingUid = "";
        render();
      });
  }

  function renderHeaderHtml() {
    const onlineLabel = host.onlineCountText || "同曲在听";
    return (
      '<div class="ncm-top-bar">' +
      '<div class="ncm-seg">' +
      '<button type="button" class="ncm-seg-btn' +
      (activeTab === "radar" ? " active" : "") +
      '" data-tab="radar"><span class="ncm-dot-g"></span>' +
      escapeHtml(onlineLabel) +
      "</button>" +
      '<button type="button" class="ncm-seg-btn' +
      (activeTab === "double" ? " active" : "") +
      '" data-tab="double">双人一起听</button>' +
      '<button type="button" class="ncm-seg-btn' +
      (activeTab === "multi" ? " active" : "") +
      '" data-tab="multi">多人一起听</button>' +
      "</div>" +
      '<div class="ncm-top-actions">' +
      (activeTab === "radar"
        ? '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="refresh-radar">' +
          (listenersLoading ? "刷新中..." : "刷新星轨") +
          "</button>"
        : '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="open-join-modal">' +
          "链接加入</button>") +
      "</div></div>"
    );
  }

  function renderRadarTab() {
    const track = getTrack();
    const countLabel = host.onlineCountText || (listeners.length > 0 ? listeners.length + "人在听" : "同曲星轨");
    const subtitle = track
      ? escapeHtml(track.title) + " - " + escapeHtml((track.artists || []).join(" / "))
      : "播放网易云歌曲查看实时同听星轨";
    const myAvatar = host.auth && host.auth.avatar_url;
    const myNick = (host.auth && host.auth.nickname) || "我";

    const nodesHtml = listeners
      .map((u, idx) => {
        const slot = ORBIT_SLOTS[idx % ORBIT_SLOTS.length];
        const hasIdentity = Boolean(u.user_id && !String(u.user_id).startsWith("anon"));
        const tagLine = (u.tags || [])
          .slice(0, 1)
          .map((tg) => '<div class="ncm-orbit-tag">' + escapeHtml(tg) + "</div>")
          .join("");
        const avatarInner = u.avatar_url
          ? '<img src="' + escapeHtml(u.avatar_url) + '" alt="" class="ncm-orbit-img" />'
          : '<div class="ncm-orbit-fallback">' + escapeHtml((u.nickname || "听").slice(0, 1)) + "</div>";
        const badge =
          u.in_room || hasIdentity
            ? '<span class="ncm-hp-badge" title="可点击邀请一起听">' + HEADPHONE_SVG + "</span>"
            : "";
        return (
          '<button type="button" class="ncm-orbit-node" data-listener-idx="' +
          idx +
          '" style="left:' +
          slot.x +
          "%;top:" +
          slot.y +
          '%">' +
          '<div class="ncm-orbit-ava-wrap" style="width:' +
          slot.size +
          "px;height:" +
          slot.size +
          'px">' +
          avatarInner +
          badge +
          "</div>" +
          (u.nickname ? '<div class="ncm-orbit-name">' + escapeHtml(u.nickname) + "</div>" : "") +
          tagLine +
          "</button>"
        );
      })
      .join("");

    let popHtml = "";
    if (selectedListener) {
      const u = selectedListener;
      const hasIdentity = Boolean(u.user_id && !String(u.user_id).startsWith("anon"));
      const tags = (u.tags || []).join(" · ") || "此刻正在和你听同一首歌";
      popHtml =
        '<div class="ncm-listener-pop">' +
        '<div class="ncm-pop-head">' +
        (u.avatar_url
          ? '<img src="' + escapeHtml(u.avatar_url) + '" alt="" class="ncm-pop-ava" />'
          : '<div class="ncm-pop-ava ncm-pop-fb">' + escapeHtml((u.nickname || "听").slice(0, 1)) + "</div>") +
        '<div class="ncm-pop-meta"><div class="ncm-pop-nick">' +
        escapeHtml(u.nickname || "正在同听的云村听友") +
        '</div><div class="ncm-pop-desc">' +
        escapeHtml(tags) +
        "</div></div>" +
        '<button type="button" class="ncm-icon-btn" data-action="close-pop">✕</button></div>' +
        '<div class="ncm-pop-actions">' +
        (hasIdentity
          ? '<button type="button" class="ncm-btn-sub" data-action="open-profile">查看主页</button>' +
            '<button type="button" class="ncm-btn-pri" data-action="invite-listener">邀请一起听</button>'
          : '<button type="button" class="ncm-btn-pri" data-action="go-double-match">' +
            "去双人随机匹配同好</button>") +
        "</div></div>";
    }

    return (
      '<div class="ncm-card ncm-radar-full">' +
      '<div class="ncm-radar-head">' +
      '<div class="ncm-radar-title">' +
      escapeHtml(countLabel) +
      '</div><div class="ncm-radar-sub">' +
      subtitle +
      "</div></div>" +
      '<div class="ncm-orbit-stage">' +
      '<div class="ncm-ring ncm-r1"></div>' +
      '<div class="ncm-ring ncm-r2"></div>' +
      '<div class="ncm-ring ncm-r3"></div>' +
      '<div class="ncm-center-me"><div class="ncm-center-ava-wrap">' +
      (myAvatar
        ? '<img src="' + escapeHtml(myAvatar) + '" alt="" class="ncm-orbit-img" />'
        : '<div class="ncm-orbit-fallback">' + escapeHtml(myNick.slice(0, 1)) + "</div>") +
      '<span class="ncm-hp-badge ncm-hp-me">' +
      HEADPHONE_SVG +
      "</span></div></div>" +
      nodesHtml +
      popHtml +
      "</div>" +
      (!listenersLoading && listeners.length === 0
        ? '<div class="ncm-empty-tip">当前曲目暂无公开同听头像，可点击上方切换「双人一起听」或「多人一起听」</div>'
        : "") +
      "</div>"
    );
  }

  function renderDoubleTab() {
    const s = host.session;
    const loggedIn = Boolean(host.auth && host.auth.logged_in);
    const inRoom = s.activeRoomId !== null;
    const partner =
      (s.users || []).find((u) => String((host.auth && host.auth.user_id) || "") !== u.user_id) ||
      (s.users || [])[1] ||
      null;

    const leftCard = inRoom
      ? '<div class="ncm-card ncm-col-card">' +
        '<div class="ncm-card-head"><span class="ncm-dot-g"></span>' +
        '<span class="ncm-card-title">正在双人一起听 · ' +
        Math.max(1, (s.users || []).length) +
        "人同步中</span>" +
        '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="refresh-double">刷新</button></div>' +
        '<div class="ncm-pair">' +
        '<div class="ncm-pair-item">' +
        (host.auth && host.auth.avatar_url
          ? '<img src="' + escapeHtml(host.auth.avatar_url) + '" class="ncm-pair-ava" />'
          : '<div class="ncm-pair-ava ncm-pop-fb">我</div>') +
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
        escapeHtml(partner ? partner.nickname : "等待好友加入") +
        "</span></div></div>" +
        '<div class="ncm-btn-stack">' +
        (s.shareUrl
          ? '<button type="button" class="ncm-btn-pri ncm-full" data-action="copy-double">' +
            "复制官方邀请链接</button>"
          : "") +
        '<div class="ncm-grid-3">' +
        '<button type="button" class="ncm-btn-sub" data-action="push-queue">推送队列</button>' +
        '<button type="button" class="ncm-btn-sub" data-action="pull-queue">拉取队列' +
        (s.syncPlaylist ? " (" + s.syncPlaylist.song_ids.length + ")" : "") +
        "</button>" +
        '<button type="button" class="ncm-btn-danger" data-action="end-double">结束</button>' +
        "</div></div></div>"
      : '<div class="ncm-card ncm-col-card ncm-center-card">' +
        '<div class="ncm-hero-icon' +
        (doubleMatching ? " pulsing" : "") +
        '">' +
        HEADPHONE_SVG +
        "</div>" +
        '<div class="ncm-hero-title">' +
        (doubleMatching ? "正在为你随机匹配同好..." : "随机匹配双人一起听") +
        "</div>" +
        '<div class="ncm-hero-sub">根据当前播放曲目与听歌口味，一键匹配此刻有缘的云村听友</div>' +
        '<div class="ncm-hero-btns">' +
        (doubleMatching
          ? '<button type="button" class="ncm-btn-danger" data-action="cancel-double-match">取消匹配</button>'
          : '<button type="button" class="ncm-btn-pri"' +
            (!loggedIn ? " disabled" : "") +
            ' data-action="start-double-match">开始随机匹配</button>' +
            '<button type="button" class="ncm-btn-sub"' +
            (s.loading || !loggedIn ? " disabled" : "") +
            ' data-action="create-double">新建双人房间</button>') +
        "</div></div>";

    const friendRows =
      friendsLoading && friends.length === 0
        ? '<div class="ncm-empty-tip">正在加载互关好友...</div>'
        : friends.length === 0
          ? '<div class="ncm-empty-tip">暂无可邀请的互关好友</div>'
          : friends
              .map((f) => {
                const isBusy = invitingUid === f.user_id;
                const tag = (f.tags || [])[0] || "互关好友";
                return (
                  '<div class="ncm-friend-row">' +
                  '<button type="button" class="ncm-friend-info" data-friend-profile="' +
                  escapeHtml(f.user_id) +
                  '">' +
                  (f.avatar_url
                    ? '<img src="' + escapeHtml(f.avatar_url) + '" class="ncm-friend-ava" />'
                    : '<div class="ncm-friend-ava ncm-pop-fb">' +
                      escapeHtml((f.nickname || "友").slice(0, 1)) +
                      "</div>") +
                  '<div class="ncm-friend-meta"><div class="ncm-friend-nick">' +
                  escapeHtml(f.nickname || "云村好友") +
                  '</div><div class="ncm-friend-tag">' +
                  escapeHtml(tag) +
                  "</div></div></button>" +
                  '<button type="button" class="ncm-btn-sub ncm-btn-sm"' +
                  (isBusy || !loggedIn ? " disabled" : "") +
                  ' data-invite-uid="' +
                  escapeHtml(f.user_id) +
                  '" data-invite-nick="' +
                  escapeHtml(f.nickname || "好友") +
                  '">' +
                  (isBusy ? "邀请中" : "邀请") +
                  "</button></div>"
                );
              })
              .join("");

    const rightCard =
      '<div class="ncm-card ncm-col-card">' +
      '<div class="ncm-card-head"><span class="ncm-card-title">邀请好友一起听</span>' +
      '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="refresh-friends">刷新</button></div>' +
      '<div class="ncm-friend-list">' +
      friendRows +
      "</div></div>";

    return '<div class="ncm-two-col">' + leftCard + rightCard + "</div>";
  }

  function renderMultiTab() {
    const loggedIn = Boolean(host.auth && host.auth.logged_in);
    const inMulti = Boolean(multiSnap && multiSnap.in_room && multiSnap.room_id);
    if (!inMulti) {
      return (
        '<div class="ncm-card ncm-center-card ncm-multi-hero">' +
        '<div class="ncm-hero-icon' +
        (multiMatching ? " pulsing" : "") +
        '">' +
        HEADPHONE_SVG +
        "</div>" +
        '<div class="ncm-hero-title">' +
        (multiMatching ? "正在随机匹配多人一起听房间..." : "多人一起听") +
        "</div>" +
        '<div class="ncm-hero-sub">随机加入正在听歌的多人房间，或以当前播放曲目一键开启开放房间</div>' +
        '<div class="ncm-hero-btns">' +
        (multiMatching
          ? '<button type="button" class="ncm-btn-danger" data-action="cancel-multi-match">取消匹配</button>'
          : '<button type="button" class="ncm-btn-pri"' +
            (multiBusy || !loggedIn ? " disabled" : "") +
            ' data-action="start-multi-match">随机匹配多人房</button>' +
            '<button type="button" class="ncm-btn-sub"' +
            (multiBusy || !loggedIn ? " disabled" : "") +
            ' data-action="create-multi">创建开放多人房</button>') +
        "</div></div>"
      );
    }

    const usersHtml = (multiSnap.users || [])
      .map(
        (u) =>
          '<span class="ncm-chip">' +
          (u.avatar_url ? '<img src="' + escapeHtml(u.avatar_url) + '" class="ncm-chip-ava" />' : "") +
          escapeHtml(u.nickname || "听友") +
          "</span>",
      )
      .join("");

    const leftCard =
      '<div class="ncm-card ncm-col-card">' +
      '<div class="ncm-card-head"><span class="ncm-dot-g"></span>' +
      '<span class="ncm-card-title">多人房间 · ' +
      Math.max(1, multiSnap.online_count || 1) +
      " 人在线</span>" +
      '<button type="button" class="ncm-btn-sub ncm-btn-sm" data-action="refresh-multi">刷新</button></div>' +
      '<div class="ncm-chips">' +
      usersHtml +
      "</div>" +
      '<div class="ncm-btn-stack">' +
      (multiSnap.share_url
        ? '<button type="button" class="ncm-btn-pri ncm-full" data-action="copy-multi">复制房间分享链接</button>'
        : "") +
      '<div class="ncm-grid-4">' +
      '<button type="button" class="ncm-btn-sub" data-action="multi-op" data-op="1">推当前歌</button>' +
      '<button type="button" class="ncm-btn-sub" data-action="multi-op" data-op="3">点赞</button>' +
      '<button type="button" class="ncm-btn-sub" data-action="multi-op" data-op="4">下一首</button>' +
      '<button type="button" class="ncm-btn-danger" data-action="exit-multi">离开</button>' +
      "</div></div></div>";

    const rightCard =
      '<div class="ncm-card ncm-col-card">' +
      '<div class="ncm-card-head"><span class="ncm-card-title">房间聊天</span></div>' +
      '<div class="ncm-chat-list">' +
      (chatRecords.length === 0
        ? '<div class="ncm-empty-tip">暂无聊天消息，发句招呼吧</div>'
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
      "</div></div>";

    return '<div class="ncm-two-col">' + leftCard + rightCard + "</div>";
  }

  function renderJoinModal() {
    if (!joinModalOpen) return "";
    return (
      '<div class="ncm-modal-mask" data-action="close-join-modal">' +
      '<div class="ncm-modal" data-stop="1">' +
      '<div class="ncm-card-head"><span class="ncm-card-title">粘贴分享链接加入</span>' +
      '<button type="button" class="ncm-icon-btn" data-action="close-join-modal">✕</button></div>' +
      '<input type="text" class="ncm-input" data-field="join-link" value="' +
      escapeHtml(joinInput) +
      '" placeholder="粘贴好友分享的网易云一起听链接..." />' +
      '<div class="ncm-pop-actions">' +
      '<button type="button" class="ncm-btn-sub" data-action="close-join-modal">取消</button>' +
      '<button type="button" class="ncm-btn-pri" data-action="submit-join-link">加入房间</button>' +
      "</div></div></div>"
    );
  }

  function render() {
    const isLight = Boolean(host.isLight);
    const activeEl = document.activeElement;
    const focusedField = activeEl && activeEl.getAttribute ? activeEl.getAttribute("data-field") : null;
    const selStart = activeEl && typeof activeEl.selectionStart === "number" ? activeEl.selectionStart : null;

    const bodyHtml =
      activeTab === "radar"
        ? renderRadarTab()
        : activeTab === "double"
          ? renderDoubleTab()
          : renderMultiTab();

    container.innerHTML =
      "<style>" +
      ".ncm-wrap{display:flex;flex-direction:column;gap:14px;height:100%;min-height:0;overflow:auto;" +
      "padding:2px 4px 10px;font-size:12px;position:relative;" +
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
      (isLight ? "rgba(255,255,255,0.92)" : "rgba(255,255,255,0.05)") +
      ";--c-pop:" +
      (isLight ? "rgba(255,255,255,0.97)" : "rgba(24,24,27,0.97)") +
      ";--c-ring:" +
      (isLight ? "rgba(0,0,0,0.065)" : "rgba(255,255,255,0.075)") +
      ";color:var(--c-tx)}" +
      ".ncm-top-bar{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-shrink:0}" +
      ".ncm-top-actions{display:flex;align-items:center;gap:8px}" +
      ".ncm-seg{display:inline-flex;gap:4px;padding:3px;border-radius:9999px;background:var(--c-sub)}" +
      ".ncm-seg-btn{display:inline-flex;align-items:center;gap:6px;border:none;background:transparent;" +
      "color:var(--c-mu);padding:6px 14px;border-radius:9999px;font-size:12px;font-weight:500;cursor:pointer}" +
      ".ncm-seg-btn.active{background:var(--ba-accent);color:var(--ba-accent-contrast,#fff)}" +
      ".ncm-dot-g{width:7px;height:7px;border-radius:9999px;background:#10b981;flex-shrink:0}" +
      ".ncm-card{background:var(--c-card);border:1px solid var(--c-bd);border-radius:20px;padding:20px}" +
      ".ncm-radar-full{flex:1;display:flex;flex-direction:column;min-height:460px;position:relative;overflow:hidden}" +
      ".ncm-radar-head{text-align:center;z-index:2}" +
      ".ncm-radar-title{font-size:22px;font-weight:700;letter-spacing:-0.02em;color:var(--c-tx)}" +
      ".ncm-radar-sub{font-size:12px;color:var(--c-mu);margin-top:4px}" +
      ".ncm-orbit-stage{position:relative;flex:1;min-height:380px;margin-top:6px}" +
      ".ncm-ring{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);" +
      "border-radius:9999px;border:1px solid var(--c-ring);pointer-events:none}" +
      ".ncm-r1{width:190px;height:190px}.ncm-r2{width:340px;height:340px}.ncm-r3{width:490px;height:490px}" +
      ".ncm-center-me{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);z-index:3}" +
      ".ncm-center-ava-wrap{position:relative;width:72px;height:72px;border-radius:9999px;padding:2px;" +
      "background:var(--c-pop);box-shadow:0 6px 20px rgba(0,0,0,0.14)}" +
      ".ncm-orbit-img,.ncm-orbit-fallback{width:100%;height:100%;border-radius:9999px;object-fit:cover;" +
      "display:flex;align-items:center;justify-content:center;background:var(--c-sub);font-weight:600}" +
      ".ncm-hp-badge{position:absolute;left:-4px;top:-4px;width:22px;height:22px;border-radius:9999px;" +
      "background:#fff;color:#3f3f46;display:flex;align-items:center;justify-content:center;" +
      "box-shadow:0 2px 8px rgba(0,0,0,0.18)}" +
      ".ncm-hp-me{width:24px;height:24px}" +
      ".ncm-orbit-node{position:absolute;transform:translate(-50%,-50%);display:flex;flex-direction:column;" +
      "align-items:center;gap:3px;background:transparent;border:none;cursor:pointer;z-index:4;" +
      "transition:transform .2s ease;max-width:116px}" +
      ".ncm-orbit-node:hover{transform:translate(-50%,-50%) scale(1.08)}" +
      ".ncm-orbit-ava-wrap{position:relative;border-radius:9999px;padding:2px;background:var(--c-pop);" +
      "box-shadow:0 4px 12px rgba(0,0,0,0.1)}" +
      ".ncm-orbit-name{font-size:11px;font-weight:500;color:var(--c-tx);max-width:100%;" +
      "overflow:hidden;text-overflow:ellipsis;white-space:nowrap}" +
      ".ncm-orbit-tag{font-size:10px;color:var(--c-mu);max-width:100%;overflow:hidden;text-overflow:ellipsis}" +
      ".ncm-two-col{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:16px;flex:1;min-height:0}" +
      "@media(max-width:860px){.ncm-two-col{grid-template-columns:1fr}}" +
      ".ncm-col-card{display:flex;flex-direction:column;gap:14px;min-height:360px}" +
      ".ncm-card-head{display:flex;align-items:center;gap:8px}.ncm-card-head button{margin-left:auto}" +
      ".ncm-card-title{font-size:13.5px;font-weight:600;color:var(--c-tx)}" +
      ".ncm-center-card{align-items:center;justify-content:center;text-align:center}" +
      ".ncm-multi-hero{flex:1;min-height:420px;display:flex;flex-direction:column;gap:14px}" +
      ".ncm-hero-icon{width:64px;height:64px;border-radius:9999px;background:var(--c-sub);" +
      "display:flex;align-items:center;justify-content:center;color:var(--ba-accent)}" +
      ".ncm-hero-icon svg{width:26px;height:26px}" +
      ".ncm-hero-icon.pulsing{animation:ncmPulse 1.6s ease-in-out infinite}" +
      "@keyframes ncmPulse{0%,100%{transform:scale(1);opacity:1}50%{transform:scale(1.08);opacity:.72}}" +
      ".ncm-hero-title{font-size:16px;font-weight:600;color:var(--c-tx)}" +
      ".ncm-hero-sub{max-width:300px;font-size:12px;color:var(--c-mu);line-height:1.5}" +
      ".ncm-hero-btns{display:flex;gap:10px;margin-top:6px;flex-wrap:wrap;justify-content:center}" +
      ".ncm-friend-list{display:flex;flex-direction:column;gap:8px;overflow-y:auto;flex:1;max-height:400px}" +
      ".ncm-friend-row{display:flex;align-items:center;justify-content:space-between;gap:10px;" +
      "padding:8px 10px;border-radius:14px;background:var(--c-sub)}" +
      ".ncm-friend-info{display:flex;align-items:center;gap:10px;min-width:0;flex:1;border:none;" +
      "background:transparent;cursor:pointer;text-align:left;padding:0}" +
      ".ncm-friend-ava{width:36px;height:36px;border-radius:9999px;object-fit:cover;flex-shrink:0}" +
      ".ncm-friend-meta{min-width:0;flex:1}" +
      ".ncm-friend-nick{font-size:12.5px;font-weight:500;color:var(--c-tx);overflow:hidden;" +
      "text-overflow:ellipsis;white-space:nowrap}" +
      ".ncm-friend-tag{font-size:11px;color:var(--c-mu);margin-top:1px}" +
      ".ncm-pair{display:flex;align-items:center;justify-content:center;gap:22px;padding:18px 0;flex:1}" +
      ".ncm-pair-item{display:flex;flex-direction:column;align-items:center;gap:6px;" +
      "font-size:11.5px;color:var(--c-mu)}" +
      ".ncm-pair-ava{width:56px;height:56px;border-radius:9999px;object-fit:cover}" +
      ".ncm-pair-empty{display:flex;align-items:center;justify-content:center;border:1px dashed var(--c-bd)}" +
      ".ncm-pair-mid{display:flex;flex-direction:column;align-items:center;gap:4px;" +
      "font-size:10.5px;color:var(--c-mu)}" +
      ".ncm-btn-stack{display:flex;flex-direction:column;gap:8px;margin-top:auto}" +
      ".ncm-btn-pri{border:none;border-radius:9999px;padding:8px 18px;background:var(--ba-accent);" +
      "color:var(--ba-accent-contrast,#fff);font-size:12px;font-weight:500;cursor:pointer}" +
      ".ncm-btn-pri:disabled,.ncm-btn-sub:disabled{opacity:.42;cursor:not-allowed}" +
      ".ncm-btn-sub{border:none;border-radius:9999px;padding:8px 14px;background:var(--c-sub);" +
      "color:var(--c-tx);font-size:11.5px;font-weight:500;cursor:pointer}" +
      ".ncm-btn-sub:hover:not(:disabled){background:var(--c-subh)}" +
      ".ncm-btn-danger{border:none;border-radius:9999px;padding:8px 14px;background:rgba(244,63,94,0.12);" +
      "color:#f43f5e;font-size:11.5px;font-weight:500;cursor:pointer}" +
      ".ncm-btn-sm{padding:5px 12px;font-size:11px}.ncm-full{width:100%}" +
      ".ncm-grid-3{display:grid;grid-template-columns:repeat(3,1fr);gap:8px}" +
      ".ncm-grid-4{display:grid;grid-template-columns:repeat(4,1fr);gap:6px}" +
      ".ncm-chips{display:flex;flex-wrap:wrap;gap:6px}.ncm-chip{display:inline-flex;align-items:center;" +
      "gap:6px;padding:4px 10px;border-radius:9999px;background:var(--c-sub);font-size:11.5px}" +
      ".ncm-chip-ava{width:20px;height:20px;border-radius:9999px;object-fit:cover}" +
      ".ncm-chat-list{flex:1;max-height:260px;overflow-y:auto;display:flex;flex-direction:column;gap:6px}" +
      ".ncm-chat-row{font-size:11.5px;line-height:1.45;color:var(--c-mu)}" +
      ".ncm-chat-row b{color:var(--c-tx);font-weight:500}" +
      ".ncm-chat-bar{display:flex;gap:8px;align-items:center;margin-top:auto}" +
      ".ncm-input{width:100%;border-radius:9999px;border:1px solid var(--c-bd);background:var(--c-inp);" +
      "color:var(--c-tx);padding:8px 14px;font-size:12px;outline:none;box-sizing:border-box}" +
      ".ncm-listener-pop{position:absolute;left:50%;bottom:14px;transform:translateX(-50%);width:290px;" +
      "background:var(--c-pop);border:1px solid var(--c-bd);border-radius:16px;padding:12px;" +
      "box-shadow:0 12px 30px rgba(0,0,0,0.18);z-index:10;backdrop-filter:blur(16px)}" +
      ".ncm-pop-head{display:flex;align-items:center;gap:10px}" +
      ".ncm-pop-ava{width:40px;height:40px;border-radius:9999px;object-fit:cover;flex-shrink:0}" +
      ".ncm-pop-fb{display:flex;align-items:center;justify-content:center;background:var(--c-sub);font-weight:600}" +
      ".ncm-pop-meta{min-width:0;flex:1}" +
      ".ncm-pop-nick{font-size:12.5px;font-weight:600;color:var(--c-tx);overflow:hidden;text-overflow:ellipsis}" +
      ".ncm-pop-desc{font-size:11px;color:var(--c-mu);margin-top:2px}" +
      ".ncm-pop-actions{display:flex;gap:8px;margin-top:10px}.ncm-pop-actions button{flex:1}" +
      ".ncm-icon-btn{background:transparent;border:none;color:var(--c-mu);cursor:pointer;padding:4px}" +
      ".ncm-empty-tip{text-align:center;color:var(--c-mu);padding:18px 8px;font-size:11.5px}" +
      ".ncm-modal-mask{position:absolute;inset:0;background:rgba(0,0,0,0.35);display:flex;" +
      "align-items:center;justify-content:center;z-index:20;backdrop-filter:blur(4px);border-radius:20px}" +
      ".ncm-modal{width:340px;background:var(--c-pop);border:1px solid var(--c-bd);border-radius:18px;" +
      "padding:16px;display:flex;flex-direction:column;gap:12px;box-shadow:0 16px 40px rgba(0,0,0,0.22)}" +
      "</style>" +
      '<div class="ncm-wrap">' +
      renderHeaderHtml() +
      bodyHtml +
      renderJoinModal() +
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
    if (field === "chat") chatInput = e.target.value;
    if (field === "join-link") joinInput = e.target.value;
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

  function onClick(e) {
    const tabBtn = e.target.closest ? e.target.closest("[data-tab]") : null;
    if (tabBtn) {
      activeTab = tabBtn.getAttribute("data-tab") || "radar";
      if (activeTab === "double") loadFriends(false);
      if (activeTab === "multi") void refreshMultiStatus();
      render();
      return;
    }
    const friendProf = e.target.closest ? e.target.closest("[data-friend-profile]") : null;
    if (friendProf) {
      const uid = friendProf.getAttribute("data-friend-profile");
      const found = friends.find((f) => f.user_id === uid);
      if (found) {
        host.openUserProfile(found.user_id, {
          nickname: found.nickname,
          avatar_url: found.avatar_url || null,
        });
      }
      return;
    }
    const invBtn = e.target.closest ? e.target.closest("[data-invite-uid]") : null;
    if (invBtn) {
      inviteUserDirect(invBtn.getAttribute("data-invite-uid"), invBtn.getAttribute("data-invite-nick"));
      return;
    }
    const nodeBtn = e.target.closest ? e.target.closest("[data-listener-idx]") : null;
    if (nodeBtn) {
      selectedListener = listeners[Number(nodeBtn.getAttribute("data-listener-idx"))] || null;
      render();
      return;
    }
    if (e.target.closest && e.target.closest("[data-stop]")) {
      const innerAct = e.target.closest("[data-action]");
      if (!innerAct) return;
    }
    const actBtn = e.target.closest ? e.target.closest("[data-action]") : null;
    if (!actBtn) return;
    const act = actBtn.getAttribute("data-action");
    if (act === "refresh-radar") {
      loadListeners(true);
    } else if (act === "refresh-friends") {
      loadFriends(true);
    } else if (act === "close-pop") {
      selectedListener = null;
      render();
    } else if (act === "open-profile" && selectedListener) {
      host.openUserProfile(selectedListener.user_id, {
        nickname: selectedListener.nickname,
        avatar_url: selectedListener.avatar_url || null,
      });
    } else if (act === "invite-listener" && selectedListener) {
      inviteUserDirect(selectedListener.user_id, selectedListener.nickname);
      selectedListener = null;
    } else if (act === "go-double-match") {
      selectedListener = null;
      activeTab = "double";
      loadFriends(false);
      render();
    } else if (act === "start-double-match") {
      const tr = getTrack();
      doubleMatching = true;
      render();
      void host
        .invokeExtension("listen_together.song_match_start", { song_id: tr ? tr.id : "" })
        .then(() => host.onNotice("已开始双人随机匹配，匹配成功后会自动同步"))
        .catch((err) => {
          doubleMatching = false;
          host.onNotice("发起随机匹配失败：" + String(err));
          render();
        });
    } else if (act === "cancel-double-match") {
      doubleMatching = false;
      render();
      void host.invokeExtension("listen_together.song_match_cancel", {}).catch(() => {});
    } else if (act === "create-double") {
      void host.session.createRoom();
    } else if (act === "refresh-double") {
      void host.session.refreshStatus();
    } else if (act === "copy-double" && host.session.shareUrl) {
      void navigator.clipboard
        .writeText(host.session.shareUrl)
        .then(() => host.onNotice("已复制官方一起听邀请链接"))
        .catch(() => host.onNotice("复制失败"));
    } else if (act === "push-queue") {
      void host.session.syncCurrentQueue();
    } else if (act === "pull-queue") {
      void host.session.pullRoomQueue();
    } else if (act === "end-double") {
      void host.session.endRoom();
    } else if (act === "start-multi-match") {
      const tr = getTrack();
      multiMatching = true;
      render();
      void host
        .invokeExtension("listen_together.multi_match_start", { song_id: tr ? tr.id : "" })
        .then(() => {
          host.onNotice("已开始多人随机匹配");
          void refreshMultiStatus();
        })
        .catch((err) => {
          multiMatching = false;
          host.onNotice("多人随机匹配失败：" + String(err));
          render();
        });
    } else if (act === "cancel-multi-match") {
      multiMatching = false;
      render();
      void host.invokeExtension("listen_together.multi_match_cancel", {}).catch(() => {});
    } else if (act === "create-multi") {
      const tr = getTrack();
      if (!tr) {
        host.onNotice("请先播放一首网易云歌曲");
        return;
      }
      multiBusy = true;
      render();
      void host
        .invokeExtension("listen_together.multi_create", { song_id: tr.id, allow_stranger: true })
        .then((res) => {
          multiSnap = res || null;
          host.onNotice("已创建多人开放房间");
        })
        .catch((err) => host.onNotice("创建失败：" + String(err)))
        .finally(() => {
          multiBusy = false;
          render();
        });
    } else if (act === "refresh-multi") {
      void refreshMultiStatus();
    } else if (act === "copy-multi" && multiSnap && multiSnap.share_url) {
      void navigator.clipboard
        .writeText(multiSnap.share_url)
        .then(() => host.onNotice("已复制多人房间分享链接"))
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
          host.onNotice("已离开多人房间");
          render();
        })
        .catch((err) => host.onNotice("离开失败：" + String(err)));
    } else if (act === "send-chat") {
      void sendMultiChat();
    } else if (act === "open-join-modal") {
      joinModalOpen = true;
      render();
    } else if (act === "close-join-modal") {
      joinModalOpen = false;
      render();
    } else if (act === "submit-join-link") {
      const parsed = parseInvite(joinInput);
      if (!parsed.roomId) {
        host.onNotice("请粘贴有效的一起听分享链接");
        return;
      }
      joinModalOpen = false;
      joinInput = "";
      if (activeTab === "multi") {
        void host
          .invokeExtension("listen_together.multi_join", {
            room_id: parsed.roomId,
            inviter_uid: parsed.inviterId,
          })
          .then((res) => {
            multiSnap = res || null;
            host.onNotice("已加入多人房间");
            render();
          })
          .catch((err) => host.onNotice("加入失败：" + String(err)));
      } else {
        void host.session.joinRoom(parsed.roomId, parsed.inviterId);
      }
      render();
    }
  }

  container.addEventListener("click", onClick);
  container.addEventListener("input", onInput);
  container.addEventListener("keydown", onKeyDown);
  startTimers();
  loadListeners(true);
  if (activeTab === "double") loadFriends(false);
  if (activeTab === "multi") void refreshMultiStatus();
  render();

  return {
    update(nextHost) {
      const prevTrack = getTrack();
      const prevTab = host.initialTab;
      host = nextHost;
      if (nextHost.initialTab && nextHost.initialTab !== prevTab) {
        activeTab = nextHost.initialTab;
        if (activeTab === "double") loadFriends(false);
        if (activeTab === "multi") void refreshMultiStatus();
      }
      const nextTrack = getTrack();
      if ((nextTrack ? nextTrack.id : "") !== (prevTrack ? prevTrack.id : "")) {
        loadListeners(false);
      } else {
        render();
      }
    },
    unmount() {
      stopTimers();
      container.removeEventListener("click", onClick);
      container.removeEventListener("input", onInput);
      container.removeEventListener("keydown", onKeyDown);
    },
  };
}

module.exports = { mount };
