import Testing
@testable import GuoAppLogic

/// 真实站源数据（2026-12-15 实测，红果）：
///   《空间囤货！末世求生》五季共享 album 7699702143464262680，但剧名分成三种 base。
///   《聚宝盆》是单部剧，没有 album，不能被并进「聚宝仙盆」。
///   「同作品改编」的 album 与「同系列」的 album 不是一回事。

private struct Item: Equatable, Sendable {
    let title: String
    var source = "hongguo"
    var album: String? = nil
}

private func group(_ items: [Item]) -> [SeriesEntry<Item>] {
    SeriesGrouping.group(items, title: \.title, source: \.source, album: \.album)
}

struct AlbumGroupingTests {
    // 报告里的重点案例：从第 5 季进入，要能看到第 1–4 季。
    @Test func spaceHoardingGroupedByAlbum() {
        let items = [
            Item(title: "空间囤货！我有四合院末世求生", album: "7699702143464262680"),
            Item(title: "空间囤货！末世求生我有四合院第二季", album: "7699702143464262680"),
            Item(title: "空间囤货！末世求生我有四合院第三季", album: "7699702143464262680"),
            Item(title: "空间囤货！末世求生我有四合院第四季", album: "7699702143464262680"),
            Item(title: "空间囤货！末世求生第五季", album: "7699702143464262680"),
        ]
        let entries = group(items)
        #expect(entries.count == 1)
        guard case .series(let series) = entries.first else {
            Issue.record("五季应归为一个系列")
            return
        }
        #expect(series.partNumbers == [1, 2, 3, 4, 5])
    }

    // 从第 5 季单独进入（列表里只有它）：仍然认得它是第 5 季，且不会因为
    // 没有其他季就把它当成第 1 季。
    @Test func enteringFromFifthSeasonKeepsItsNumber() {
        let entries = group([Item(title: "空间囤货！末世求生第五季", album: "7699702143464262680")])
        guard case .single = entries.first else {
            Issue.record("单条时按单部处理")
            return
        }
        #expect(SeriesTitle.parse("空间囤货！末世求生第五季")?.part == 5)
    }

    // 《聚宝盆》没有 album：不能被并进聚宝仙盆那个系列。
    @Test func singleDramaWithoutAlbumStaysAlone() {
        let items = [
            Item(title: "聚宝盆"),
            Item(title: "聚宝盆，穷途尽处是富贵"),
            Item(title: "聚宝仙盆之杂灵根才是真BOSS第十七季", album: "7619198149772446782"),
            Item(title: "聚宝仙盆之杂灵根才是真BOSS第十八季", album: "7619198149772446782"),
        ]
        let entries = group(items)
        var seriesCount = 0
        var singles = 0
        for entry in entries {
            switch entry {
            case .series(let series):
                seriesCount += 1
                #expect(series.partNumbers == [17, 18])
            case .single(let item):
                singles += 1
                #expect(item.title.hasPrefix("聚宝盆"))
            }
        }
        #expect(seriesCount == 1)
        #expect(singles == 2)
    }

    // 不同 album 的剧即使名字像，也不能并成一个系列。
    @Test func differentAlbumsNeverMerge() {
        let items = [
            Item(title: "聚宝仙盆之杂灵根才是真BOSS第二季", album: "7619198149772446782"),
            Item(title: "聚宝仙盆灵界篇第一季", album: "7652284790778891326"),
        ]
        let entries = group(items)
        #expect(entries.count == 2)
        for entry in entries {
            guard case .single = entry else {
                Issue.record("不同 album 不应合并")
                return
            }
        }
    }

    // 不同站源即使剧名完全一样，也不能合并（album 相同也不行）。
    @Test func differentSourcesNeverMerge() {
        let items = [
            Item(title: "霸总第二部", source: "hongguo", album: "1"),
            Item(title: "霸总第二部", source: "hema", album: "1"),
        ]
        #expect(group(items).count == 2)
    }

    // 没有 album 时退回按剧名归组：原有行为不能坏。
    @Test func fallsBackToTitleWhenNoAlbum() {
        let items = [Item(title: "霸总"), Item(title: "霸总第二部")]
        let entries = group(items)
        #expect(entries.count == 1)
        guard case .series(let series) = entries.first else {
            Issue.record("无 album 时应按剧名归组")
            return
        }
        #expect(series.partNumbers == [1, 2])
    }

    // 只有部分季带 album 时：带 album 的成系列，没带的不能硬塞进去。
    @Test func partialAlbumsDoNotFakeSeasons() {
        let items = [
            Item(title: "某剧第一季", album: "42"),
            Item(title: "某剧第二季", album: "42"),
            Item(title: "某剧第三季"),
        ]
        let entries = group(items)
        var seriesParts: [Int] = []
        for entry in entries {
            if case .series(let series) = entry { seriesParts = series.partNumbers }
        }
        #expect(seriesParts == [1, 2], "第三季没 album 时不应被塞进带 album 的系列")
    }
}
