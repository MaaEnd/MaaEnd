#pragma once

#include <map>
#include <mutex>
#include <tuple>

#include "../detail/TemplateTypes.h"
#include "GridProfiles.h"

namespace characterrecognition::detail
{

using Templates = std::vector<iconrecognition::detail::PreparedTemplate>;

class PortraitCatalog
{
public:
    PortraitCatalog(const std::filesystem::path& data_root, std::filesystem::path portrait_root);
    bool initialize();
    CharacterInfo character(const std::string& id);
    Templates select(const Layout& layout, const std::vector<std::string>& ids);

private:
    Templates buildTemplates(const Layout& layout) const;

    bool initializeUnlocked();

    std::filesystem::path data_root_;
    std::filesystem::path portrait_root_;
    bool initialized_ = false;
    std::map<std::string, CharacterInfo> characters_;
    std::mutex mutex_;
    // 派驻与侧栏使用同尺寸的 charicon，但遮挡区域不同，不能复用彼此的模板。
    std::map<std::tuple<PortraitKind, CardAnchor, int, int>, Templates> cache_;
};

} // namespace characterrecognition::detail
