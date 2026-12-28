#pragma once

namespace essencereserve
{

// 注册独立扫描器，与 EssenceFilter 分开维护待处理格子和跟踪状态。
bool RegisterRecognitions();
bool RegisterFilterRecognition();

} // namespace essencereserve
