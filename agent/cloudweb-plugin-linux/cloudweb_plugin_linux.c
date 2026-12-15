#include <poll.h>
#include <pthread.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>

#ifndef MAA_PLUGIN_EXPORTS
#define MAA_PLUGIN_EXPORTS
#endif
#include <MaaFramework/MaaAPI.h>
#include <MaaPlugin/MaaPluginPort.h>

MAA_PLUGIN_API const char* GetPluginVersion(void)
{
    return "1.0.0";
}

MAA_PLUGIN_API uint32_t GetApiVersion(void)
{
    return 1;
}

static void cloudweb_runtime_path(const char* name, char* buffer, size_t size)
{
    const char* runtime = getenv("XDG_RUNTIME_DIR");
    if (runtime && runtime[0]) {
        snprintf(buffer, size, "%s/%s", runtime, name);
    }
    else {
        snprintf(buffer, size, "/tmp/%s-%u", name, (unsigned)getuid());
    }
}

static int cloudweb_enabled(void)
{
    char path[108];
    cloudweb_runtime_path("maaend-cloud-web.controller", path, sizeof(path));

    FILE* file = fopen(path, "r");
    if (!file) {
        return 0;
    }
    char value[8] = { 0 };
    size_t read_size = fread(value, 1, sizeof(value) - 1, file);
    fclose(file);
    value[read_size] = '\0';
    return value[0] == '1';
}

static int connect_shell(void)
{
    char path[108];
    cloudweb_runtime_path("maaend-cloud-web.sock", path, sizeof(path));

    int fd = socket(AF_UNIX, SOCK_STREAM, 0);
    if (fd < 0) {
        return -1;
    }

    struct sockaddr_un addr;
    memset(&addr, 0, sizeof(addr));
    addr.sun_family = AF_UNIX;
    snprintf(addr.sun_path, sizeof(addr.sun_path), "%s", path);

    if (connect(fd, (const struct sockaddr*)&addr, sizeof(addr)) != 0) {
        close(fd);
        return -1;
    }
    return fd;
}

static const char* skip_space(const char* pos)
{
    while (*pos == ' ' || *pos == '\t' || *pos == '\n' || *pos == '\r') {
        pos++;
    }
    return pos;
}

static const char* skip_json_string(const char* pos)
{
    if (!pos || *pos != '"') {
        return NULL;
    }
    pos++;
    while (*pos && *pos != '"') {
        if (*pos == '\\' && pos[1]) {
            pos++;
        }
        pos++;
    }
    return *pos == '"' ? pos + 1 : NULL;
}

static const char* skip_json_value(const char* pos)
{
    if (!pos) {
        return NULL;
    }
    if (*pos == '"') {
        return skip_json_string(pos);
    }
    if (*pos == '{' || *pos == '[') {
        int depth = 0;
        while (*pos) {
            if (*pos == '"') {
                pos = skip_json_string(pos);
                if (!pos) {
                    return NULL;
                }
                continue;
            }
            if (*pos == '{' || *pos == '[') {
                depth++;
            }
            else if (*pos == '}' || *pos == ']') {
                depth--;
                if (depth == 0) {
                    return pos + 1;
                }
            }
            pos++;
        }
        return NULL;
    }
    while (*pos && *pos != ',' && *pos != '}' && *pos != ']' && *pos != ' ' && *pos != '\t' && *pos != '\n' && *pos != '\r') {
        pos++;
    }
    return pos;
}

// 只在指定对象的直接键里查找，避免读到后续字段里的同名键
static const char* object_find(const char* object, const char* key)
{
    if (!object) {
        return NULL;
    }
    const char* pos = skip_space(object);
    if (*pos != '{') {
        return NULL;
    }
    pos++;
    size_t key_len = strlen(key);
    while (*pos) {
        pos = skip_space(pos);
        if (*pos == '}') {
            return NULL;
        }
        if (*pos != '"') {
            return NULL;
        }
        pos++;
        const char* key_start = pos;
        while (*pos && *pos != '"') {
            if (*pos == '\\' && pos[1]) {
                pos++;
            }
            pos++;
        }
        if (*pos != '"') {
            return NULL;
        }
        int match = (size_t)(pos - key_start) == key_len && strncmp(key_start, key, key_len) == 0;
        pos++;
        pos = skip_space(pos);
        if (*pos != ':') {
            return NULL;
        }
        pos = skip_space(pos + 1);
        if (match) {
            return pos;
        }
        pos = skip_json_value(pos);
        if (!pos) {
            return NULL;
        }
        pos = skip_space(pos);
        if (*pos == ',') {
            pos++;
            continue;
        }
        return NULL;
    }
    return NULL;
}

static const char* find_key(const char* json, const char* key)
{
    char pattern[64];
    snprintf(pattern, sizeof(pattern), "\"%s\"", key);
    const char* pos = strstr(json, pattern);
    return pos ? pos + strlen(pattern) : NULL;
}

// 返回 key 之后、冒号后第一个非空白字符；不是合法 key 时返回 NULL
static const char* value_after(const char* key_pos)
{
    if (!key_pos) {
        return NULL;
    }
    while (*key_pos && *key_pos != ':') {
        key_pos++;
    }
    return *key_pos == ':' ? skip_space(key_pos + 1) : NULL;
}

static const char* find_value(const char* json, const char* key)
{
    return value_after(find_key(json, key));
}

static int parse_int(const char** cursor, int* out)
{
    const char* pos = *cursor;
    if (!pos) {
        return 0;
    }
    int sign = 1;
    if (*pos == '-') {
        sign = -1;
        pos++;
    }
    if (*pos < '0' || *pos > '9') {
        return 0;
    }
    int value = 0;
    while (*pos >= '0' && *pos <= '9') {
        value = value * 10 + (*pos - '0');
        pos++;
    }
    *out = sign * value;
    *cursor = pos;
    return 1;
}

static int parse_int64(const char** cursor, int64_t* out)
{
    const char* pos = *cursor;
    if (!pos) {
        return 0;
    }
    int sign = 1;
    if (*pos == '-') {
        sign = -1;
        pos++;
    }
    if (*pos < '0' || *pos > '9') {
        return 0;
    }
    int64_t value = 0;
    while (*pos >= '0' && *pos <= '9') {
        value = value * 10 + (*pos - '0');
        pos++;
    }
    *out = sign * value;
    *cursor = pos;
    return 1;
}

static int json_int(const char* json, const char* key)
{
    const char* pos = find_value(json, key);
    int value = 0;
    return parse_int(&pos, &value) ? value : 0;
}

static void forward_relative(const char* details)
{
    int fd = connect_shell();
    if (fd < 0) {
        return;
    }

    char line[96];
    int len = snprintf(
        line,
        sizeof(line),
        "{\"type\":\"relative\",\"dx\":%d,\"dy\":%d}\n",
        json_int(details, "dx"),
        json_int(details, "dy"));
    if (len > 0) {
        ssize_t written = write(fd, line, (size_t)len);
        (void)written;
    }

    close(fd);
}

static int parse_int_array(const char* pos, int* out, int capacity, int* count)
{
    if (!pos || *pos != '[') {
        return 0;
    }
    pos = skip_space(pos + 1);
    int n = 0;
    if (*pos == ']') {
        *count = 0;
        return 1;
    }
    while (*pos) {
        if (n >= capacity || !parse_int(&pos, &out[n])) {
            return 0;
        }
        n++;
        pos = skip_space(pos);
        if (*pos == ']') {
            *count = n;
            return 1;
        }
        if (*pos != ',') {
            return 0;
        }
        pos = skip_space(pos + 1);
    }
    return 0;
}

static int parse_string_at(const char** cursor, char* out, size_t size)
{
    const char* pos = *cursor;
    if (!pos || *pos != '"' || size == 0) {
        return 0;
    }
    pos++;
    size_t index = 0;
    while (*pos && *pos != '"') {
        if (*pos == '\\' && pos[1]) {
            pos++;
        }
        if (index + 1 < size) {
            out[index++] = *pos;
        }
        pos++;
    }
    if (*pos != '"') {
        return 0;
    }
    out[index] = '\0';
    *cursor = pos + 1;
    return 1;
}

static int json_string(const char* json, const char* key, char* out, size_t size)
{
    const char* pos = find_value(json, key);
    return parse_string_at(&pos, out, size);
}

#define NODE_CACHE_SIZE 256
#define NODE_NAME_SIZE 128

typedef enum {
    SCROLL_TARGET_OWN,
    SCROLL_TARGET_NODE,
    SCROLL_TARGET_POINT,
    SCROLL_TARGET_RECT,
} scroll_target_kind;

// 节点 Scroll 参数的解析结果，目标位置在动作开始时按识别结果再解析
typedef struct {
    int valid;
    int dx;
    int dy;
    scroll_target_kind target_kind;
    char target_node[NODE_NAME_SIZE];
    int rect[4];
    int offset[4];
} scroll_spec;

typedef struct {
    int x;
    int y;
    int dx;
    int dy;
} scroll_info;

// 外壳画面固定 1280x720，与 controller 的截图和 libei 坐标空间一致
#define SHELL_WIDTH 1280
#define SHELL_HEIGHT 720

static int is_true_token(const char* pos)
{
    if (strncmp(pos, "true", 4) != 0) {
        return 0;
    }
    char next = pos[4];
    return next == '\0' || next == ' ' || next == '\t' || next == '\n' || next == '\r' || next == ',' || next == '}' || next == ']';
}

static scroll_spec parse_node_scroll(const char* json)
{
    scroll_spec spec = { 0 };
    const char* action = object_find(json, "action");
    const char* type = action ? object_find(action, "type") : NULL;
    if (!type || strncmp(type, "\"Scroll\"", 8) != 0) {
        return spec;
    }

    const char* param = object_find(action, "param");
    const char* dx = param ? object_find(param, "dx") : NULL;
    const char* dy = param ? object_find(param, "dy") : NULL;
    if ((dx && !parse_int(&dx, &spec.dx)) || (dy && !parse_int(&dy, &spec.dy))) {
        return spec;
    }
    if (spec.dx == 0 && spec.dy == 0) {
        return spec;
    }

    const char* target = param ? object_find(param, "target") : NULL;
    if (!target || is_true_token(target)) {
        spec.target_kind = SCROLL_TARGET_OWN;
    }
    else if (*target == '"') {
        if (!parse_string_at(&target, spec.target_node, sizeof(spec.target_node)) || spec.target_node[0] == '\0') {
            return spec;
        }
        spec.target_kind = SCROLL_TARGET_NODE;
    }
    else if (*target == '[') {
        int values[4] = { 0 };
        int count = 0;
        if (!parse_int_array(target, values, 4, &count) || (count != 2 && count != 4)) {
            return spec;
        }
        spec.target_kind = count == 2 ? SCROLL_TARGET_POINT : SCROLL_TARGET_RECT;
        for (int i = 0; i < count; i++) {
            spec.rect[i] = values[i];
        }
    }
    else {
        return spec;
    }

    const char* target_offset = param ? object_find(param, "target_offset") : NULL;
    if (target_offset) {
        int count = 0;
        if (!parse_int_array(target_offset, spec.offset, 4, &count) || count != 4) {
            return spec;
        }
    }

    spec.valid = 1;
    return spec;
}

static int clamp_to_screen(int x, int y, int* out_x, int* out_y)
{
    if (x < 0) {
        x = 0;
    }
    if (x >= SHELL_WIDTH) {
        x = SHELL_WIDTH - 1;
    }
    if (y < 0) {
        y = 0;
    }
    if (y >= SHELL_HEIGHT) {
        y = SHELL_HEIGHT - 1;
    }
    *out_x = x;
    *out_y = y;
    return 1;
}

static int rect_center(int x, int y, int w, int h, const int offset[4], int* out_x, int* out_y)
{
    x += offset[0];
    y += offset[1];
    w += offset[2];
    h += offset[3];
    if (w <= 0 || h <= 0) {
        return 0;
    }
    return clamp_to_screen(x + w / 2, y + h / 2, out_x, out_y);
}

static int resolve_literal_rect(const scroll_spec* spec, int* out_x, int* out_y)
{
    int x = spec->rect[0];
    int y = spec->rect[1];
    int w = spec->rect[2];
    int h = spec->rect[3];
    if (w < 0) {
        w = -w;
        x -= w;
    }
    if (h < 0) {
        h = -h;
        y -= h;
    }
    if (x < 0) {
        x += SHELL_WIDTH;
    }
    if (y < 0) {
        y += SHELL_HEIGHT;
    }
    if (w == 0) {
        w = SHELL_WIDTH - x;
    }
    if (h == 0) {
        h = SHELL_HEIGHT - y;
    }
    return rect_center(x, y, w, h, spec->offset, out_x, out_y);
}

static int resolve_literal_point(const scroll_spec* spec, int* out_x, int* out_y)
{
    int x = spec->rect[0];
    int y = spec->rect[1];
    if (x < 0) {
        x += SHELL_WIDTH;
    }
    if (y < 0) {
        y += SHELL_HEIGHT;
    }
    x += spec->offset[0] + spec->offset[2] / 2;
    y += spec->offset[1] + spec->offset[3] / 2;
    return clamp_to_screen(x, y, out_x, out_y);
}

static int recognition_box(MaaTasker* tasker, MaaRecoId reco_id, int box[4])
{
    if (!tasker || reco_id == MaaInvalidId) {
        return 0;
    }
    MaaBool hit = 0;
    MaaRect rect = { 0 };
    if (!MaaTaskerGetRecognitionDetail(tasker, reco_id, NULL, NULL, &hit, &rect, NULL, NULL, NULL) || !hit) {
        return 0;
    }
    box[0] = rect.x;
    box[1] = rect.y;
    box[2] = rect.width;
    box[3] = rect.height;
    return 1;
}

static int resolve_node_box(MaaContext* context, const char* target_node, int box[4])
{
    char node_name[NODE_NAME_SIZE];
    if (strncmp(target_node, "[Anchor]", 8) == 0) {
        MaaStringBuffer* buffer = MaaStringBufferCreate();
        if (!buffer) {
            return 0;
        }
        int ok = MaaContextGetAnchor(context, target_node + 8, buffer);
        const char* anchor_node = ok ? MaaStringBufferGet(buffer) : NULL;
        if (!anchor_node || anchor_node[0] == '\0') {
            MaaStringBufferDestroy(buffer);
            return 0;
        }
        snprintf(node_name, sizeof(node_name), "%s", anchor_node);
        MaaStringBufferDestroy(buffer);
    }
    else {
        snprintf(node_name, sizeof(node_name), "%s", target_node);
    }

    MaaTasker* tasker = MaaContextGetTasker(context);
    if (!tasker) {
        return 0;
    }
    MaaNodeId node_id = MaaInvalidId;
    if (!MaaTaskerGetLatestNode(tasker, node_name, &node_id) || node_id == MaaInvalidId) {
        return 0;
    }
    MaaRecoId reco_id = MaaInvalidId;
    MaaActId action_id = MaaInvalidId;
    MaaBool completed = 0;
    MaaStringBuffer* name_buffer = MaaStringBufferCreate();
    if (!name_buffer) {
        return 0;
    }
    int ok = MaaTaskerGetNodeDetail(tasker, node_id, name_buffer, &reco_id, &action_id, &completed);
    MaaStringBufferDestroy(name_buffer);
    if (!ok || reco_id == MaaInvalidId) {
        return 0;
    }
    return recognition_box(tasker, reco_id, box);
}

static int resolve_own_box(MaaContext* context, const char* details_json, int box[4])
{
    const char* reco = object_find(details_json, "reco_id");
    int64_t reco_id = MaaInvalidId;
    if (!parse_int64(&reco, &reco_id) || reco_id == MaaInvalidId) {
        return 0;
    }
    MaaTasker* tasker = MaaContextGetTasker(context);
    return recognition_box(tasker, (MaaRecoId)reco_id, box);
}

static int resolve_scroll(const scroll_spec* spec, MaaContext* context, const char* details_json, scroll_info* info)
{
    if (!spec->valid) {
        return 0;
    }

    int x = 0;
    int y = 0;
    int box[4];
    switch (spec->target_kind) {
    case SCROLL_TARGET_OWN:
        if (!resolve_own_box(context, details_json, box) || !rect_center(box[0], box[1], box[2], box[3], spec->offset, &x, &y)) {
            clamp_to_screen(SHELL_WIDTH / 2, SHELL_HEIGHT / 2, &x, &y);
        }
        break;
    case SCROLL_TARGET_NODE:
        if (!resolve_node_box(context, spec->target_node, box) || !rect_center(box[0], box[1], box[2], box[3], spec->offset, &x, &y)) {
            return 0;
        }
        break;
    case SCROLL_TARGET_POINT:
        resolve_literal_point(spec, &x, &y);
        break;
    case SCROLL_TARGET_RECT:
        if (!resolve_literal_rect(spec, &x, &y)) {
            return 0;
        }
        break;
    default:
        return 0;
    }

    info->x = x;
    info->y = y;
    info->dx = spec->dx;
    info->dy = spec->dy;
    return 1;
}

static char node_cache_names[NODE_CACHE_SIZE][NODE_NAME_SIZE];
static scroll_spec node_cache_scroll[NODE_CACHE_SIZE];
static size_t node_cache_count = 0;
static pthread_mutex_t node_cache_mutex = PTHREAD_MUTEX_INITIALIZER;

// 节点数据查询要读资源，按名字缓存；一次任务里同一节点会反复出现
static scroll_spec node_scroll_spec(void* context, const char* name)
{
    pthread_mutex_lock(&node_cache_mutex);
    for (size_t i = 0; i < node_cache_count; ++i) {
        if (strcmp(node_cache_names[i], name) == 0) {
            scroll_spec cached = node_cache_scroll[i];
            pthread_mutex_unlock(&node_cache_mutex);
            return cached;
        }
    }
    pthread_mutex_unlock(&node_cache_mutex);

    scroll_spec spec = { 0 };
    MaaStringBuffer* buffer = MaaStringBufferCreate();
    if (buffer) {
        if (MaaContextGetNodeData((MaaContext*)context, name, buffer)) {
            spec = parse_node_scroll(MaaStringBufferGet(buffer));
        }
        MaaStringBufferDestroy(buffer);
    }

    pthread_mutex_lock(&node_cache_mutex);
    if (node_cache_count < NODE_CACHE_SIZE && strlen(name) < NODE_NAME_SIZE) {
        snprintf(node_cache_names[node_cache_count], NODE_NAME_SIZE, "%s", name);
        node_cache_scroll[node_cache_count] = spec;
        node_cache_count++;
    }
    pthread_mutex_unlock(&node_cache_mutex);
    return spec;
}

// 在动作开始前同步滚动目标，页面收到滚轮后外壳回执，节点动作才继续
static void forward_scroll(const scroll_info* info)
{
    int fd = connect_shell();
    if (fd < 0) {
        return;
    }

    char line[128];
    int len = snprintf(
        line,
        sizeof(line),
        "{\"type\":\"wheel\",\"x\":%d,\"y\":%d,\"dx\":%d,\"dy\":%d}\n",
        info->x,
        info->y,
        info->dx,
        info->dy);
    if (len > 0 && write(fd, line, (size_t)len) > 0) {
        struct pollfd pfd = { .fd = fd, .events = POLLIN };
        if (poll(&pfd, 1, 250) > 0) {
            char reply[64];
            ssize_t read_size = read(fd, reply, sizeof(reply));
            (void)read_size;
        }
    }

    close(fd);
}

MAA_PLUGIN_API void OnContextEvent(void* handle, const char* message, const char* details_json, void* trans_arg)
{
    (void)trans_arg;

    if (!message || !details_json) {
        return;
    }
    if (strcmp(message, "Node.Action.Starting") != 0) {
        return;
    }
    if (!cloudweb_enabled()) {
        return;
    }

    char name[NODE_NAME_SIZE];
    if (!json_string(details_json, "name", name, sizeof(name)) || name[0] == '\0') {
        return;
    }
    scroll_spec spec = node_scroll_spec(handle, name);
    scroll_info info = { 0 };
    if (!resolve_scroll(&spec, (MaaContext*)handle, details_json, &info)) {
        return;
    }
    forward_scroll(&info);
}

MAA_PLUGIN_API void OnControllerEvent(void* handle, const char* message, const char* details_json, void* trans_arg)
{
    (void)handle;
    (void)trans_arg;

    if (!message || !details_json) {
        return;
    }
    if (strcmp(message, "Controller.Action.Starting") != 0) {
        return;
    }
    if (!strstr(details_json, "\"relative_move\"")) {
        return;
    }
    if (!cloudweb_enabled()) {
        return;
    }
    forward_relative(details_json);
}
