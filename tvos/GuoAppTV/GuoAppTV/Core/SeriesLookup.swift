import Foundation

/// 应用里共用的系列查询：用核心搜索（会补齐缺失的分部）实现 SeriesCache 的搜索。
///
/// 这里才传 `albums: true`：核心会顺带补齐系列键（红果的 related_album_id）。
/// 搜索页不传——用户要求保持原来的响应速度，而补 album 要查几次详情（约 5~8 秒）。
/// 详情页一次只查一个系列，这点代价换来的是「从第五季也能找到第一季」。
enum SeriesLookup {
    static let shared = SeriesCache<Drama>(
        search: { source, query in
            try? await CoreClient.shared
                .catalog(source: source, query: query, albums: true)
                .items
        },
        id: { $0.id },
        title: { $0.title },
        source: { $0.source },
        album: { $0.albumId }
    )
}
