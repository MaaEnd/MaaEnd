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

static void forward_relative(const char* details)
{
    char path[108];
    cloudweb_socket_path(path, sizeof(path));

    int fd = socket(AF_UNIX, SOCK_STREAM, 0);
    if (fd < 0) {
        return;
    }

    struct sockaddr_un addr;
    memset(&addr, 0, sizeof(addr));
    addr.sun_family = AF_UNIX;
    snprintf(addr.sun_path, sizeof(addr.sun_path), "%s", path);

    if (connect(fd, (const struct sockaddr*)&addr, sizeof(addr)) == 0) {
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
    }

    close(fd);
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
