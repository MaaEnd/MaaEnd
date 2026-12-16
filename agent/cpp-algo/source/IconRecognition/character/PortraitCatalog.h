#pragma once

#include <map>
#include <mutex>
#include <tuple>

#include "../detail/TemplateTypes.h"
#include "GridProfiles.h"

namespace charactericon::detail
{

using Templates = std::vector<iconrecognition::detail::PreparedTemplate>;

class PortraitCatalog
{
public:
    PortraitCatalog(const std::filesystem::path& data_root, std::filesystem::path portrait_root);
    const CharacterInfo& character(const std::string& id) const;
    Templates select(const Layout& layout, const std::vector<std::string>& ids, cv::Rect window);

private:
    Templates buildTemplates(const Layout& layout) const;

    std::filesystem::path portrait_root_;
    std::map<std::string, CharacterInfo> characters_;
    std::mutex mutex_;
    // 同一头像类型和尺寸共用一套遮挡规则，与面板位置和行列间距无关。
    std::map<std::tuple<PortraitKind, int, int>, Templates> cache_;
};

} // namespace charactericon::detail
