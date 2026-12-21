// 换号时跳过首屏。地图登录、退出后都会刷新，先移除标记，避免刷新后反复跳过。
const switching = location.hash === "#maaend-switch-account";
const previousRoleKey = "maaend.zipline.previousRole";
if (switching) {
    history.replaceState(history.state, "", location.pathname + location.search);
}

// 只复制地图页自己取回的标记，不重放请求，也不读取登录凭据。
const marks = [];
const roles = new Set();
const covered = new Set();
let pending = 0;
let timer;

function markRequest(input) {
    const url = new URL(input, location.href);
    if (!url.pathname.endsWith("/map/mark/list")) return;
    const role = url.searchParams.get("roleId");
    if (!/^\d{8,12}$/.test(role)) return;
    if (switching) {
        sessionStorage.setItem(previousRoleKey, role);
        return;
    }
    // 用户可能在退出前刷新网页，仍不能提交原账号的标记。
    if (role === sessionStorage.getItem(previousRoleKey)) return;
    return {role, mapId: url.searchParams.get("mapId")};
}

function collect(request, body) {
    const entries = body?.data?.saveMarks;
    if (!Array.isArray(entries)) return;
    for (const entry of entries) {
        const mapId = entry?.mapId || request.mapId;
        const pos = entry?.pos;
        if (!mapId || !pos) continue;
        // 必须先用原始角色号比对，两名角色打码后可能恰好相同。
        roles.add(request.role);
        covered.add(mapId);
        marks.push({mapId, templateId: entry.templateId, levelId: entry.levelId, pos: {x: pos.x, y: pos.y, z: pos.z}});
    }
}

function finishRequest() {
    if (--pending || !marks.length) return;
    if (roles.size !== 1) {
        MaaWeb.postMessage("submit", JSON.stringify({error: "multiple_roles"}));
        return;
    }
    // 对应 data/MapNavigator/zipline_frames.json 的标定地图，只影响静默时间，不过滤新地图。
    const complete = covered.has("map01") && covered.has("map02");
    timer = setTimeout(
        () => {
            const [roleId] = roles;
            MaaWeb.postMessage("submit", JSON.stringify({role_id: roleId, marks}));
        },
        complete ? 1200 : 20000,
    );
}

const originalFetch = window.fetch;
window.fetch = function (input, ...args) {
    const response = originalFetch.call(this, input, ...args);
    const request = markRequest(input instanceof Request ? input.url : input);
    if (request) {
        clearTimeout(timer);
        ++pending;
        response
            .then((res) => res.ok && res.clone().json())
            .then((body) => collect(request, body))
            .catch(() => {}) // 请求失败或响应不是 JSON，交给地图页自行处理。
            .finally(finishRequest);
    }
    return response;
};

const originalOpen = XMLHttpRequest.prototype.open;
XMLHttpRequest.prototype.open = function (method, url, ...args) {
    originalOpen.call(this, method, url, ...args);
    const request = markRequest(url);
    if (!request) return;
    this.addEventListener(
        "loadstart",
        () => {
            clearTimeout(timer);
            ++pending;
        },
        {once: true},
    );
    this.addEventListener(
        "loadend",
        () => {
            try {
                if (this.status < 200 || this.status >= 300) return;
                const body = this.responseType === "json" ? this.response : JSON.parse(this.responseText);
                collect(request, body);
            } catch {
                // 同 fetch，忽略非 JSON 响应。
            } finally {
                finishRequest();
            }
        },
        {once: true},
    );
};
