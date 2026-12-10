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

static void cloudweb_socket_path(char* buffer, size_t size)
{
    const char* runtime = getenv("XDG_RUNTIME_DIR");
    if (runtime && runtime[0]) {
        snprintf(buffer, size, "%s/maaend-cloud-web.sock", runtime);
    }
    else {
        snprintf(buffer, size, "/tmp/maaend-cloud-web.sock-%u", (unsigned)getuid());
    }
}

static void cloudweb_marker_path(char* buffer, size_t size)
{
    const char* runtime = getenv("XDG_RUNTIME_DIR");
    if (runtime && runtime[0]) {
        snprintf(buffer, size, "%s/maaend-cloud-web.controller", runtime);
    }
    else {
        snprintf(buffer, size, "/tmp/maaend-cloud-web.controller-%u", (unsigned)getuid());
    }
}

static int cloudweb_enabled(void)
{
    char path[108];
    cloudweb_marker_path(path, sizeof(path));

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

static int json_int(const char* json, const char* key)
{
    char pattern[32];
    snprintf(pattern, sizeof(pattern), "\"%s\"", key);
    const char* pos = strstr(json, pattern);
    if (!pos) {
        return 0;
    }
    pos += strlen(pattern);
    while (*pos && *pos != ':') {
        pos++;
    }
    if (*pos != ':') {
        return 0;
    }
    return (int)strtol(pos + 1, NULL, 10);
}

static int connect_shell(void)
{
    char path[108];
    cloudweb_socket_path(path, sizeof(path));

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

static const char* skip_space(const char* pos)
{
    while (*pos == ' ' || *pos == '\t' || *pos == '\n' || *pos == '\r') {
        pos++;
    }
    return pos;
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

static int parse_int4(const char* pos, int out[4])
{
    if (!pos || *pos != '[') {
        return 0;
    }
    pos++;
    for (int i = 0; i < 4; i++) {
        if (!parse_int(&pos, &out[i])) {
            return 0;
        }
        pos = skip_space(pos);
        if (i < 3) {
            if (*pos != ',') {
                return 0;
            }
            pos++;
        }
    }
    return *pos == ']';
}

static int json_string(const char* json, const char* key, char* out, size_t size)
{
    const char* pos = find_value(json, key);
    if (!pos || *pos != '"') {
        return 0;
    }
    pos++;
    size_t index = 0;
    while (*pos && *pos != '"' && index + 1 < size) {
        if (*pos == '\\' && pos[1]) {
            pos++;
        }
        out[index++] = *pos++;
    }
    out[index] = '\0';
    return 1;
}

// scroll_info 是节点数据里可直接使用的滚动目标与刻度；target 不是字面量矩形时 has_point 为 0
typedef struct {
    int has_point;
    int x;
    int y;
    int dx;
    int dy;
} scroll_info;

// 外壳画面固定 1280x720，与 controller 的截图和 libei 坐标空间一致
#define SHELL_WIDTH 1280
#define SHELL_HEIGHT 720

// 取目标区域中心；target 不是字面量矩形时不猜测坐标
static scroll_info parse_node_scroll(const char* json)
{
    scroll_info info = { 0 };
    const char* action = find_value(json, "action");
    const char* type = action && *action == '{' ? find_value(action, "type") : NULL;
    if (!type || strncmp(type, "\"Scroll\"", 8) != 0) {
        return info;
    }

    const char* param = find_value(action, "param");
    const char* dx = param ? find_value(param, "dx") : NULL;
    const char* dy = param ? find_value(param, "dy") : NULL;
    if (!parse_int(&dx, &info.dx) || !parse_int(&dy, &info.dy)) {
        return info;
    }

    int rect[4];
    if (!parse_int4(param ? find_value(param, "target") : NULL, rect)) {
        return info;
    }

    int offset[4] = { 0, 0, 0, 0 };
    const char* target_offset = param ? find_value(param, "target_offset") : NULL;
    if (target_offset && *target_offset == '[' && !parse_int4(target_offset, offset)) {
        return info;
    }

    int x = rect[0], y = rect[1], w = rect[2], h = rect[3];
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
    x += offset[0];
    y += offset[1];
    w += offset[2];
    h += offset[3];
    if (w <= 0 || h <= 0) {
        return info;
    }

    // 目标区域的中心，滚动只需落在区域内；越界时钳到屏幕边缘
    int point_x = x + w / 2;
    int point_y = y + h / 2;
    if (point_x < 0) {
        point_x = 0;
    }
    if (point_x >= SHELL_WIDTH) {
        point_x = SHELL_WIDTH - 1;
    }
    if (point_y < 0) {
        point_y = 0;
    }
    if (point_y >= SHELL_HEIGHT) {
        point_y = SHELL_HEIGHT - 1;
    }
    info.has_point = 1;
    info.x = point_x;
    info.y = point_y;
    return info;
}

#define NODE_CACHE_SIZE 256
#define NODE_NAME_SIZE 128

static char node_cache_names[NODE_CACHE_SIZE][NODE_NAME_SIZE];
static scroll_info node_cache_scroll[NODE_CACHE_SIZE];
static size_t node_cache_count = 0;
static pthread_mutex_t node_cache_mutex = PTHREAD_MUTEX_INITIALIZER;

// 节点数据查询要读资源，按名字缓存；一次任务里同一节点会反复出现
static scroll_info node_scroll_info(void* context, const char* name)
{
    pthread_mutex_lock(&node_cache_mutex);
    for (size_t i = 0; i < node_cache_count; ++i) {
        if (strcmp(node_cache_names[i], name) == 0) {
            scroll_info cached = node_cache_scroll[i];
            pthread_mutex_unlock(&node_cache_mutex);
            return cached;
        }
    }
    pthread_mutex_unlock(&node_cache_mutex);

    scroll_info info = { 0 };
    MaaStringBuffer* buffer = MaaStringBufferCreate();
    if (buffer) {
        if (MaaContextGetNodeData((MaaContext*)context, name, buffer)) {
            info = parse_node_scroll(MaaStringBufferGet(buffer));
        }
        MaaStringBufferDestroy(buffer);
    }

    pthread_mutex_lock(&node_cache_mutex);
    if (node_cache_count < NODE_CACHE_SIZE && strlen(name) < NODE_NAME_SIZE) {
        snprintf(node_cache_names[node_cache_count], NODE_NAME_SIZE, "%s", name);
        node_cache_scroll[node_cache_count] = info;
        node_cache_count++;
    }
    pthread_mutex_unlock(&node_cache_mutex);
    return info;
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
    scroll_info info = node_scroll_info(handle, name);
    if (!info.has_point) {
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
