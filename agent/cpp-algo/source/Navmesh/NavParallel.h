#pragma once

#include <algorithm>
#include <atomic>
#include <cstddef>
#include <cstdint>
#include <thread>
#include <vector>

namespace navmesh
{

inline constexpr unsigned kNavThreadCap = 8;
inline constexpr int64_t kNavSerialFloor = 1 << 16; // 元素数低于此值走单线程

inline std::atomic<unsigned>& NavWorkerOverride()
{
    static std::atomic<unsigned> value { 0 };
    return value;
}

// 仅供测试改线程数, 生产代码不调用
inline void SetNavWorkerLimit(unsigned limit)
{
    NavWorkerOverride().store(limit);
}

// 全进程寻路线程总数上限, 含发起规划的线程
inline size_t NavThreadBudget()
{
    const unsigned forced = NavWorkerOverride().load();
    if (forced != 0) {
        return forced;
    }
    return std::clamp<size_t>(std::thread::hardware_concurrency() / 2, 1, kNavThreadCap);
}

inline std::atomic<size_t>& NavBusyWorkers()
{
    static std::atomic<size_t> value { 0 };
    return value;
}

inline size_t AcquireNavWorkers(size_t want)
{
    const size_t cap = NavThreadBudget() - 1;
    std::atomic<size_t>& busy = NavBusyWorkers();
    size_t cur = busy.load();
    size_t grant = 0;
    do {
        grant = cur < cap ? std::min(want, cap - cur) : 0;
        if (grant == 0) {
            return 0;
        }
    } while (!busy.compare_exchange_weak(cur, cur + grant));
    return grant;
}

inline void ReleaseNavWorkers(size_t count)
{
    NavBusyWorkers().fetch_sub(count);
}

struct ReleaseNavWorkersOnExit
{
    size_t count;

    ~ReleaseNavWorkersOnExit() { ReleaseNavWorkers(count); }
};

void LowerNavThreadPriority();

inline size_t NavWorkerCount(int64_t n)
{
    const size_t avail = NavThreadBudget();
    if (n < kNavSerialFloor || avail <= 1) {
        return 1;
    }
    return avail;
}

// 用于每个元素是一整块瓦的循环, 不受 kNavSerialFloor 限制
inline size_t NavWorkerCountForBlocks(int64_t n)
{
    const size_t avail = NavThreadBudget();
    if (n <= 1 || avail <= 1) {
        return 1;
    }
    return static_cast<size_t>(std::min<int64_t>(n, static_cast<int64_t>(avail)));
}

struct ChunkSplit
{
    int64_t n = 0;
    int64_t step = 1;
    size_t count = 1;
};

template <class F>
void run_chunk_stride(const ChunkSplit& split, size_t first, size_t stride, F& fn)
{
    for (size_t w = first; w < split.count; w += stride) {
        const int64_t b = split.step * static_cast<int64_t>(w);
        fn(w, b, std::min(split.n, b + split.step));
    }
}

// fn(w, begin, end) 跑第 w 块, 线程不够时一个线程跑多块, 用 jthread 是为了抛出时自动 join
template <class F>
void ParallelChunks(int64_t n, size_t chunks, F&& fn)
{
    if (n <= 0) {
        return;
    }
    const int64_t nc = static_cast<int64_t>(std::max<size_t>(1, chunks));
    const int64_t step = (n + nc - 1) / nc;
    const ChunkSplit split { n, step, static_cast<size_t>((n + step - 1) / step) };
    const size_t extra = AcquireNavWorkers(split.count - 1);
    const ReleaseNavWorkersOnExit release_on_exit { extra };
    std::vector<std::jthread> pool;
    pool.reserve(extra);
    for (size_t t = 1; t <= extra; ++t) {
        pool.emplace_back([&fn, &split, t, extra] {
            LowerNavThreadPriority();
            run_chunk_stride(split, t, extra + 1, fn);
        });
    }
    run_chunk_stride(split, 0, extra + 1, fn);
    for (std::jthread& th : pool) {
        th.join();
    }
}

template <class F>
void run_task_queue(std::atomic<size_t>* next, size_t n, F& fn)
{
    for (size_t i = next->fetch_add(1); i < n; i = next->fetch_add(1)) {
        fn(i);
    }
}

// 各任务完成次序不定
template <class F>
void ParallelTasks(size_t n, F&& fn)
{
    std::atomic<size_t> next { 0 };
    const size_t extra = n > 1 ? AcquireNavWorkers(n - 1) : 0;
    const ReleaseNavWorkersOnExit release_on_exit { extra };
    std::vector<std::jthread> pool;
    pool.reserve(extra);
    for (size_t t = 0; t < extra; ++t) {
        pool.emplace_back([&fn, &next, n] {
            LowerNavThreadPriority();
            run_task_queue(&next, n, fn);
        });
    }
    run_task_queue(&next, n, fn);
    for (std::jthread& th : pool) {
        th.join();
    }
}

// 按块序拼接各桶, 结果与线程数无关
template <class T>
void ConcatBins(std::vector<T>* out, const std::vector<std::vector<T>>& bins)
{
    size_t total = out->size();
    for (const std::vector<T>& bin : bins) {
        total += bin.size();
    }
    out->reserve(total);
    for (const std::vector<T>& bin : bins) {
        out->insert(out->end(), bin.begin(), bin.end());
    }
}

}
