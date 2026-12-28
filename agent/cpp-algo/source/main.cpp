#include <filesystem>
#include <iostream>
#include <string>
#include <system_error>
#include <thread>

#include <meojson/json.hpp>

#include <MaaAgentServer/MaaAgentServerAPI.h>
#include <MaaFramework/Global/MaaGlobal.h>
#include <MaaUtils/Platform.h>
#ifdef _WIN32
#include <MaaUtils/SafeWindows.hpp>
#endif

#include "Common/CrashHandler.h"
#include "Common/MacAppHost.h"
#include "Common/ParentProcessWatcher.h"
#include "Common/SystemMonitor.h"
#include "Common/paths.h"
#include "EssenceGridScan/EssenceGridScan.h"
#include "EssenceReserve/Recognition.h"
#include "EssenceReward/EssenceReward.h"
#include "IconRecognition/IconRecognitionRecognition.h"
#include "IconRecognition/character/CharacterRecognition.h"
#include "MapLocator/MapLocateAction.h"
#include "MapNavigator/MapNavigator.h"
#include "MapNavigator/MapNavmeshQuery.h"
#include "RealTimeTask/RealTimeTaskAction.h"
#include "Test/test.h"
#include "WorldMap/WorldMapFind.h"
#include "Zipline/ZiplineImportAction.h"
#include "my_reco_1/my_reco_1.h"
#include "utils.h"

namespace
{
constexpr const char* kLogDir = "debug/cpp-algo/debug";

#ifdef _WIN32
// DLL 随安装包部署，与项目资源同属安装根目录
bool setup_dll_directory()
{
    const std::filesystem::path maafw_dir = common::InstallPath("maafw");
    return SetDllDirectoryW(maafw_dir.c_str()) != 0;
}
#endif

bool initialize_logging()
{
    bool logging = true;
    MaaLoggingLevel stdout_level = MaaLoggingLevel_Error;
    const auto config_path = common::UserDataPath(MAA_NS::path("config/maa_option.json"));
    std::error_code ec;
    const bool config_exists = std::filesystem::exists(config_path, ec);
    if (ec) {
        std::cerr << "Failed to access config/maa_option.json: " << ec.message() << "; using logging defaults" << std::endl;
    }
    else if (config_exists) {
        // 与主进程配置格式保持一致，允许 UTF-8 BOM 和注释；不创建或回写配置。
        const auto config = json::open(config_path, true, true);
        if (!config || !config->is_object()) {
            std::cerr << "Failed to read config/maa_option.json as a JSON object; using logging defaults" << std::endl;
        }
        else {
            if (config->contains("logging")) {
                if (const auto value = config->find<bool>("logging")) {
                    logging = *value;
                }
                else {
                    std::cerr << "Invalid logging in config/maa_option.json; using true" << std::endl;
                }
            }
            if (config->contains("stdout_level")) {
                const auto value = config->find<double>("stdout_level");
                if (value && *value >= static_cast<double>(MaaLoggingLevel_Off) && *value <= static_cast<double>(MaaLoggingLevel_All)
                    && *value == static_cast<MaaLoggingLevel>(*value)) {
                    stdout_level = static_cast<MaaLoggingLevel>(*value);
                }
                else {
                    std::cerr << "Invalid stdout_level in config/maa_option.json; using Error" << std::endl;
                }
            }
        }
    }

    // AgentServer 只支持日志选项，图像保存等配置由主进程负责。
    std::string log_dir = logging ? MAA_NS::path_to_utf8_string(common::UserDataPath(MAA_NS::path(kLogDir))) : "";
    if (!MaaGlobalSetOption(MaaGlobalOption_LogDir, log_dir.data(), log_dir.size())) {
        std::cerr << "Failed to set AgentServer LogDir" << std::endl;
        return false;
    }
    if (!MaaGlobalSetOption(MaaGlobalOption_StdoutLevel, &stdout_level, sizeof(stdout_level))) {
        std::cerr << "Failed to set AgentServer StdoutLevel" << std::endl;
        return false;
    }
    return true;
}
} // namespace

int main(int argc, char** argv)
{
    try {
        common::InstallDir();
        common::UserDataDir();
    }
    catch (const std::exception& error) {
        std::cerr << "Failed to resolve install and user data directories: " << error.what() << std::endl;
        return -1;
    }

#ifdef _WIN32
    if (!setup_dll_directory()) {
        std::cerr << "Warning: Failed to set DLL directory to maafw" << std::endl;
    }
#endif

    if (argc < 2) {
        std::cerr << "Usage: cpp-algo <socket_id>" << std::endl;
        std::cerr << "socket_id is provided by AgentIdentifier." << std::endl;
        return -1;
    }

    if (!initialize_logging()) {
        return -1;
    }

    // 转储落到 maafw.log 同一目录，报 issue 打包日志时会一并带上。
    common::InstallCrashHandler(common::UserDataPath(MAA_NS::path(kLogDir)));

    // 父进程一旦退出立刻结束自己，避免 MXU/MFAA 崩溃后 cpp-algo 残留。
    common::StartParentProcessWatcher();

    Test();

    common::StartSystemMonitor();

    MaaAgentServerRegisterCustomRecognition("EssenceRewardRecognition", essencereward::Recognize, nullptr);
    essencegridscan::EssenceGrid essence_grid;

    MaaAgentServerRegisterCustomRecognition("MyReco1", ChildCustomRecognitionCallback, nullptr);
    MaaAgentServerRegisterCustomRecognition("MapLocateRecognition", maplocator::MapLocateRecognitionRun, nullptr);
    MaaAgentServerRegisterCustomRecognition("MapLocateAssertLocation", maplocator::MapLocateAssertLocationRun, nullptr);
    MaaAgentServerRegisterCustomRecognition("MapNavmeshQuery", mapnavmesh::MapNavmeshQueryRun, nullptr);
    MaaAgentServerRegisterCustomRecognition(
        "EssenceGridAdvanceRecognition",
        essencegridscan::EssenceGrid::advanceRecognitionRun,
        &essence_grid);
    MaaAgentServerRegisterCustomRecognition(
        "EssenceGridPendingRecognition",
        essencegridscan::EssenceGrid::pendingRecognitionRun,
        &essence_grid);
    MaaAgentServerRegisterCustomRecognition(
        "EssenceGridDetailRecognition",
        essencegridscan::EssenceGrid::detailRecognitionRun,
        &essence_grid);
    MaaAgentServerRegisterCustomAction("EssenceGridResetAction", essencegridscan::EssenceGrid::resetActionRun, &essence_grid);
    if (!essencereserve::RegisterRecognitions() || !essencereserve::RegisterFilterRecognition()) {
        std::cerr << "Failed to register EssenceReserve recognitions\n";
        return -1;
    }
    MaaAgentServerRegisterCustomRecognition("IconRecognition", iconrecognition::IconRecognitionRun, nullptr);
    MaaAgentServerRegisterCustomRecognition("CharacterRecognition", characterrecognition::CharacterRecognitionRun, nullptr);
    MaaAgentServerRegisterCustomRecognition("MapFind", worldmap::MapFindRun, nullptr);
    MaaAgentServerRegisterCustomAction("MapNavigateAction", mapnavigator::MapNavigateActionRun, nullptr);
    MaaAgentServerRegisterCustomAction("RealTimeTaskAction", realtimetask::RealTimeTaskActionRun, nullptr);
#if defined(MAAEND_HAVE_WEBVIEW2) || defined(MAAEND_HAVE_WEBKIT) || defined(__ANDROID__)
    // Android 由 MaaFwApp 提供网页，Linux 桌面仍由 go-service 注册同名动作。
    MaaAgentServerRegisterCustomAction("ZiplineImport", zipline::ZiplineImportActionRun, nullptr);
#endif

    const char* identifier = argv[argc - 1];

    MaaAgentServerStartUp(identifier);

#ifdef __APPLE__
    std::thread agent([] {
        MaaAgentServerJoin();
        common::macapp::QuitMainLoop();
    });
    common::macapp::RunMainLoop();
    agent.join();
#else
    MaaAgentServerJoin();
#endif

    MaaAgentServerShutDown();

    return 0;
}
