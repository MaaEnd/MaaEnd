#pragma once

#include <filesystem>
#include <memory>
#include <vector>

#include <MaaUtils/NoWarningCV.hpp>

#include "ItemRecognitionTypes.h"

namespace iconrecognition
{

namespace detail
{

const std::vector<std::string>& DefaultItemFilters(GridType type);

} // namespace detail

class ItemRecognizer
{
public:
    explicit ItemRecognizer(std::filesystem::path data_root);
    ~ItemRecognizer();

    ItemRecognizer(const ItemRecognizer&) = delete;
    ItemRecognizer& operator=(const ItemRecognizer&) = delete;
    ItemRecognizer(ItemRecognizer&&) noexcept;
    ItemRecognizer& operator=(ItemRecognizer&&) noexcept;

    bool initialize();
    bool preload(const std::vector<RecognitionRequest>& requests);
    RecognitionResult recognize(const cv::Mat& image, const RecognitionRequest& request) const;

private:
    class Impl;
    std::unique_ptr<Impl> impl_;
};

} // namespace iconrecognition
