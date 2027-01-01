// 云终末地的页面策略，按输入来源区分控制器输入与用户的物理输入。外壳调用：
//   __maaShellExpect(x, y, dx, dy, press) 派发控制器的鼠标事件前登记坐标，相对移动另带位移，按下带 press=true；派发按键前不带参数调用
//   __maaShellArmScroll()                 下一次自动化移动要落到滚动目标，放行 1px 位移让 SDK 更新云端指针
//   __maaShellSetForeground(bool)         外壳窗口是否在前台
//   __maaShellSetHideFloatingBall(bool)   后台或自动化输入期间是否隐藏云游戏悬浮球并让点击穿透
(() => {
    // 只覆盖真正最小化：Chromium 会把页面标记为隐藏，SDK 随即停发心跳；遮挡由浏览器启动参数处理
    for (const [name, value] of [["hidden", false], ["visibilityState", "visible"]]) {
        Object.defineProperty(Document.prototype, name, {configurable: true, get: () => value});
    }

    // WebGL2 画质增强的像素随显卡而变，还会替换下面按键修复依赖的原始视频
    const getContext = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (type, ...args) {
        return type === "webgl2" ? null : getContext.call(this, type, ...args);
    };

    // 官网按指针类型选择串流模式，键盘等无指针启动时则检测触屏能力。
    // 只让主页面按无触屏的键鼠设备启动，保留 iframe 的原始输入信息。
    if (window === window.top) {
        Object.defineProperty(PointerEvent.prototype, "pointerType", {configurable: true, get: () => "mouse"});
        Object.defineProperty(navigator, "maxTouchPoints", {configurable: true, get: () => 0});
    }

    const kExpectTtlMs = 1000;
    const expected = [];
    let foreground = true;
    let hideFloatingBall = false;
    let lastAutomatedAt = -Infinity;
    let lastPhysicalPressAt = -Infinity;
    let pendingTurn = null;
    // SDK 丢弃位移为 0 的移动，云端的指针就停在上一次点击处。滚动前由外壳置位，放行定位移动的 1px 位移
    let scrollArm = null;

    function setMovement(event, x, y) {
        Object.defineProperties(event, {
            movementX: {value: x},
            movementY: {value: y},
        });
    }

    // 隐藏云游戏悬浮球与网络延迟角标（精简/详细模式）并让点击穿透到底层游戏画布；
    // 不改 opacity 以避免触发悬浮球组件自带的渐隐过渡
    let floatingBallStyleInjected = false;
    function ensureFloatingBallStyle() {
        if (floatingBallStyleInjected) return;
        const container = document.head || document.documentElement;
        if (!container) return;
        const style = document.createElement("style");
        style.textContent =
            'html[data-maa-hide-floating-ball] div:has(> button[aria-label="游戏菜单"]),' +
            " html[data-maa-hide-floating-ball] #game-video ~ div:has(svg):not(:has(input, textarea, button)) {" +
            " visibility: hidden !important; pointer-events: none !important; }";
        container.appendChild(style);
        floatingBallStyleInjected = true;
    }

    function syncFloatingBallVisibility() {
        ensureFloatingBallStyle();
        const shouldHide = hideFloatingBall && (!foreground || lastAutomatedAt >= lastPhysicalPressAt);
        if (document.documentElement) {
            document.documentElement.toggleAttribute("data-maa-hide-floating-ball", shouldHide);
        }
    }

    if (document.readyState === "loading") {
        document.addEventListener("DOMContentLoaded", syncFloatingBallVisibility, {once: true});
    } else {
        syncFloatingBallVisibility();
    }

    window.__maaShellExpect = (x, y, dx = 0, dy = 0, press = false) => {
        lastAutomatedAt = performance.now();
        syncFloatingBallVisibility();
        if (x === undefined) return;
        expected.push({x, y, dx, dy, press: !!press, time: lastAutomatedAt});
        if (expected.length > 64) expected.shift();
    };
    window.__maaShellTurn = (dx, dy) => {
        lastAutomatedAt = performance.now();
        pendingTurn = {dx, dy, time: lastAutomatedAt, dispatchTimeStamp: undefined};
        syncFloatingBallVisibility();
    };
    window.__maaShellArmScroll = () => {
        lastAutomatedAt = performance.now();
        scrollArm = {until: lastAutomatedAt + 1000};
        syncFloatingBallVisibility();
        return true;
    };

    function takeScrollArm(event) {
        if (!scrollArm || event.buttons) return false;
        const now = performance.now();
        if (now > scrollArm.until) {
            scrollArm = null;
            return false;
        }
        // 同一次派发的 pointerrawupdate / pointermove / mousemove 时间相近，都放行，
        // 免得 SDK 监听的那一种恰好拿到 0 位移
        scrollArm.until = now + 100;
        return true;
    }
    window.__maaShellSetForeground = (value) => {        foreground = !!value;
        syncFloatingBallVisibility();
    };
    window.__maaShellSetHideFloatingBall = (value) => {
        hideFloatingBall = !!value;
        syncFloatingBallVisibility();
    };

    // 按事件的创建时间判断过期：主线程被长任务占住时，处理时间会比派发晚得多
    function findExpected(event, forPress = false) {
        while (expected.length && event.timeStamp - expected[0].time > kExpectTtlMs) expected.shift();
        return expected.findLast(
            (item) =>
                item.x === event.clientX &&
                item.y === event.clientY &&
                (!forPress || (item.press && (!item.pressed || item.pressTimeStamp === event.timeStamp))),
        );
    }

    // SDK 把 movementX 乘以串流宽 / 屏幕物理宽后发给云端
    function sdkMovementScale() {
        const video = document.getElementById("WelinkGameVideo");
        if (!video || !video.videoWidth || !video.videoHeight) return {x: 1, y: 1};
        const ratio = window.devicePixelRatio || 1;
        return {
            x: video.videoWidth / Math.round(screen.width * ratio),
            y: video.videoHeight / Math.round(screen.height * ratio),
        };
    }

    // 云游戏 SDK 会在鼠标事件里校验键盘修饰位；原生 Libei 的鼠标事件不带键盘修饰位，
    // SDK 会把已按下的 Alt 当成卡键自动抬起，导致 Alt 光标模式下点击失效。
    const heldModifiers = {alt: false, ctrl: false, shift: false, meta: false};
    function modifierName(event) {
        switch (event.key) {
            case "Alt": return "alt";
            case "Control": return "ctrl";
            case "Shift": return "shift";
            case "Meta": return "meta";
            default: return null;
        }
    }
    function setHeldModifier(event, value) {
        const name = modifierName(event);
        if (name) heldModifiers[name] = value;
    }
    window.addEventListener("keydown", (event) => setHeldModifier(event, true), true);
    window.addEventListener("keyup", (event) => setHeldModifier(event, false), true);
    window.addEventListener("blur", () => {
        heldModifiers.alt = heldModifiers.ctrl = heldModifiers.shift = heldModifiers.meta = false;
    }, true);
    function applyModifiers(event) {
        const props = {};
        if (heldModifiers.alt && !event.altKey) props.altKey = {value: true};
        if (heldModifiers.ctrl && !event.ctrlKey) props.ctrlKey = {value: true};
        if (heldModifiers.shift && !event.shiftKey) props.shiftKey = {value: true};
        if (heldModifiers.meta && !event.metaKey) props.metaKey = {value: true};
        if (Object.keys(props).length) Object.defineProperties(event, props);
    }
    for (const type of ["mousedown", "mouseup", "mousemove", "pointermove", "pointerrawupdate", "wheel", "mousewheel"]) {
        window.addEventListener(type, applyModifiers, {capture: true, passive: false});
    }

    // 点击始终放行：在后台窗口上点击属于用户的主动操作。SDK 在游戏元素上同时监听了鼠标与指针事件
    const kHoverTypes = [
        "mousemove", "mouseover", "mouseout", "mouseenter", "mouseleave", "wheel", "mousewheel",
        "pointermove", "pointerrawupdate", "pointerover", "pointerout", "pointerenter", "pointerleave",
    ];
    const kMoveTypes = new Set(["mousemove", "pointermove", "pointerrawupdate"]);
    for (const type of [...kHoverTypes, "mousedown"]) {
        window.addEventListener(
            type,
            (event) => {
                if (!event.isTrusted) return;
                if (kMoveTypes.has(type)) {
                    if (pendingTurn) {
                        pendingTurn.dispatchTimeStamp ??= event.timeStamp;
                        if (pendingTurn.dispatchTimeStamp === event.timeStamp) {
                            const scale = sdkMovementScale();
                            setMovement(event, pendingTurn.dx / scale.x, pendingTurn.dy / scale.y);
                            return;
                        }
                    }
                    if (takeScrollArm(event)) {
                        // 与 Windows 一致：位移必须是正的 1px，SDK 才会更新云端指针，方向无所谓
                        const scale = sdkMovementScale();
                        const mx = (event.movementX ? Math.sign(event.movementX) : 1) / scale.x;
                        const my = (event.movementY ? Math.sign(event.movementY) : 0) / scale.y;
                        setMovement(event, mx, my);
                        return;
                    }
                    setMovement(event, 0, 0);
                    return;
                }
                const entry = findExpected(event, type === "mousedown");
                if (type === "mousedown") {
                    if (entry) {
                        entry.pressed = true;
                        entry.pressTimeStamp = event.timeStamp;
                    } else {
                        lastPhysicalPressAt = performance.now();
                        syncFloatingBallVisibility();
                    }
                    return;
                }

                if (!entry) {
                    if (!foreground) {
                        event.stopImmediatePropagation();
                        if (event.cancelable) event.preventDefault();
                    }
                    return;
                }

                // 登记的位移只给同一次派发产生的指针与鼠标事件，它们的 timeStamp 相同
                if (kMoveTypes.has(type) && (entry.dx || entry.dy)) {
                    entry.dispatchTimeStamp ??= event.timeStamp;
                    if (entry.dispatchTimeStamp === event.timeStamp) {
                        const scale = sdkMovementScale();
                        setMovement(event, entry.dx / scale.x, entry.dy / scale.y);
                        return;
                    }
                }

                // SDK 丢弃位移为 0 的移动，控制器点击前的定位移动就不会带动镜头；拖动保留位移
                if (kMoveTypes.has(type) && !event.buttons) {
                    setMovement(event, 0, 0);
                }
            },
            {capture: true, passive: false},
        );
    }

    // 只有最近一次物理点击晚于最后一次控制器输入时才放行指针锁定。
    // 必须保持可写：SDK 在严格模式下先执行 e.requestPointerLock = e.requestPointerLock，
    // 只读属性会让赋值抛异常并被 SDK 吞掉，锁定根本发不出去
    const requestPointerLock = Element.prototype.requestPointerLock;
    Element.prototype.requestPointerLock = function (...args) {
        if (lastAutomatedAt >= lastPhysicalPressAt) {
            return Promise.reject(new DOMException("Pointer lock is not available after automated input.", "NotAllowedError"));
        }
        return requestPointerLock.apply(this, args);
    };

    // 鼠标离开视频或窗口失焦后 SDK 不再发送按键，直到视频收到 mouseenter；
    // 在同一个 keydown 里、SDK 的 document 监听之前补发
    window.addEventListener(
        "keydown",
        (event) => {
            if (!event.isTrusted) return;
            const video = document.getElementById("WelinkGameVideo");
            if (video && video.readyState >= 2 && !video.paused) {
                const target = document.getElementById("gamePlayLayer") || video;
                target.dispatchEvent(new MouseEvent("mouseenter", {view: window}));
            }
        },
        true,
    );
})();
