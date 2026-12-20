#include "audit_labels.h"

#include <cstring>
#include <stdexcept>

#include <windows.h>

#include "Common/JsoncFile.h"

namespace
{

std::wstring Utf8ToWide(const std::string& text)
{
    const int length = MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()), nullptr, 0);
    if (length <= 0) {
        return {};
    }
    std::wstring result(static_cast<std::size_t>(length), L'\0');
    MultiByteToWideChar(CP_UTF8, 0, text.data(), static_cast<int>(text.size()), result.data(), length);
    return result;
}

} // namespace

json::object LoadAuditNames(const std::filesystem::path& data_root)
{
    const auto locale = common::OpenJsoncFile(data_root.parent_path().parent_path() / "locales/interface/zh_cn.json");
    if (!locale || !locale->is_object()) {
        throw std::runtime_error("Cannot load display names from zh_cn.json");
    }
    return locale->as_object();
}

std::string AuditName(const json::object& names, const std::string& key, const std::string& id)
{
    return names.contains(key) && names.at(key).is_string() ? names.at(key).as_string() : id;
}

void DrawUtf8Labels(cv::Mat& image, const std::vector<TextLabel>& labels)
{
    if (labels.empty()) {
        return;
    }
    cv::Mat bgra;
    cv::cvtColor(image, bgra, cv::COLOR_BGR2BGRA);
    BITMAPINFO info {};
    info.bmiHeader.biSize = sizeof(BITMAPINFOHEADER);
    info.bmiHeader.biWidth = bgra.cols;
    info.bmiHeader.biHeight = -bgra.rows;
    info.bmiHeader.biPlanes = 1;
    info.bmiHeader.biBitCount = 32;
    info.bmiHeader.biCompression = BI_RGB;

    void* pixels = nullptr;
    HDC dc = CreateCompatibleDC(nullptr);
    HBITMAP bitmap = CreateDIBSection(dc, &info, DIB_RGB_COLORS, &pixels, nullptr, 0);
    if (dc == nullptr || bitmap == nullptr || pixels == nullptr) {
        if (bitmap != nullptr) {
            DeleteObject(bitmap);
        }
        if (dc != nullptr) {
            DeleteDC(dc);
        }
        throw std::runtime_error("unable to initialize UTF-8 text renderer");
    }
    std::memcpy(pixels, bgra.data, bgra.total() * bgra.elemSize());
    const HGDIOBJ previous_bitmap = SelectObject(dc, bitmap);
    SetBkMode(dc, TRANSPARENT);
    for (const auto& label : labels) {
        const std::wstring text = Utf8ToWide(label.text);
        HFONT font = CreateFontW(
            -label.height,
            0,
            0,
            0,
            FW_NORMAL,
            FALSE,
            FALSE,
            FALSE,
            DEFAULT_CHARSET,
            OUT_DEFAULT_PRECIS,
            CLIP_DEFAULT_PRECIS,
            CLEARTYPE_QUALITY,
            DEFAULT_PITCH | FF_DONTCARE,
            L"Microsoft YaHei UI");
        const HGDIOBJ previous_font = SelectObject(dc, font);
        SetTextColor(dc, RGB(label.color[2], label.color[1], label.color[0]));
        TextOutW(dc, label.origin.x, label.origin.y, text.data(), static_cast<int>(text.size()));
        SelectObject(dc, previous_font);
        DeleteObject(font);
    }
    std::memcpy(bgra.data, pixels, bgra.total() * bgra.elemSize());
    SelectObject(dc, previous_bitmap);
    DeleteObject(bitmap);
    DeleteDC(dc);
    cv::cvtColor(bgra, image, cv::COLOR_BGRA2BGR);
}
