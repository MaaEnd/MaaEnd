#include "account_identity.h"

#include <algorithm>
#include <cctype>
#include <string>

#include <MaaUtils/Logger.h>

namespace zipline
{

namespace
{

constexpr size_t kMinUidDigits = 8;
constexpr size_t kMaxUidDigits = 12;
constexpr size_t kMaskStart = 3;
constexpr std::string_view kMaskFill = "xxx";

bool is_digit(unsigned char ch)
{
    return std::isdigit(ch) != 0;
}

} // namespace

bool IsValidRawUid(std::string_view uid)
{
    return uid.size() >= kMinUidDigits && uid.size() <= kMaxUidDigits && std::all_of(uid.begin(), uid.end(), is_digit);
}

std::optional<std::string> MaskUidForAccount(std::string_view uid)
{
    if (!IsValidRawUid(uid)) {
        LogError << "ZiplineAccount: UID format is invalid" << VAR(uid.size());
        return std::nullopt;
    }
    std::string masked(uid);
    masked.replace(kMaskStart, kMaskFill.size(), kMaskFill);
    return masked;
}

bool IsValidAccountId(std::string_view account_id)
{
    if (account_id.size() < kMinUidDigits || account_id.size() > kMaxUidDigits
        || account_id.substr(kMaskStart, kMaskFill.size()) != kMaskFill) {
        return false;
    }
    const auto head = account_id.substr(0, kMaskStart);
    const auto tail = account_id.substr(kMaskStart + kMaskFill.size());
    return std::all_of(head.begin(), head.end(), is_digit) && std::all_of(tail.begin(), tail.end(), is_digit);
}

} // namespace zipline
