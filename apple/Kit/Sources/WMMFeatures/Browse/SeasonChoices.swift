import WMMModel

/// What a long press on a season tab offers (Apple TV), in this order.
public enum SeasonChoice: Hashable, Sendable {
    /// Mark Season N watched, or unwatched.
    case mark
    /// Request season N, while missing episodes show.
    case request
    /// Search now, for admins while missing episodes show.
    case search
    /// Monitor, for admins while missing episodes show.
    case monitor
}

/// A season tab's long press: under the season's name, each choice in its
/// button's words.
public struct SeasonChoices: Hashable, Sendable {
    public struct Item: Hashable, Sendable, Identifiable {
        public let choice: SeasonChoice
        /// "Mark Season 1 unwatched", "Request season 4", "Search now", "Monitor".
        public let label: String
        public var id: SeasonChoice { choice }
    }

    /// The tab's season.
    public let season: Int
    public let items: [Item]

    /// Over the choices: "Season 1", or "Specials".
    public var title: String { seasonName(season) }

    /// What holding Select on the tab does, for the hint while it has focus:
    /// its one choice ("Mark Season 1 unwatched"), or "More for Season 4".
    public var hint: String { items.count == 1 ? items[0].label : "More for \(seasonName(season))" }
}

extension ShowPageModel {
    /// What a long press on `tab` offers: Mark Season N watched (or
    /// unwatched) when the season has episodes on disk, then, while missing
    /// episodes show, Request, Search now and Monitor as the season offers
    /// them. Nil when it offers nothing.
    ///
    /// Focus on a tab chooses its season, so reaching the button at the
    /// tabs' end from an earlier tab passes the later ones, and the button
    /// acts on the last; the long press is how an earlier season is marked.
    /// It offers nothing until the tab's season is the one on screen: the
    /// choices act on the season on screen, and offered while another is
    /// still there they would act on that one.
    public func seasonChoices(_ tab: Int) -> SeasonChoices? {
        guard tab == selectedSeason, loadedSeason?.value?.season.number == tab else { return nil }
        var items: [SeasonChoices.Item] = []
        if canMarkSeason { items.append(.init(choice: .mark, label: markSeasonLabel(tab, watched: seasonWatched))) }
        if missingShown {
            if canRequestSeason { items.append(.init(choice: .request, label: seasonRequestLabel)) }
            if canSearchNow { items.append(.init(choice: .search, label: "Search now")) }
            if canMonitor { items.append(.init(choice: .monitor, label: "Monitor")) }
        }
        return items.isEmpty ? nil : SeasonChoices(season: tab, items: items)
    }

    /// Apple TV's button at the end of the tabs, naming the season it marks:
    /// "Mark Season 2 watched". Nil before a season is chosen.
    public var seasonToggleNamedLabel: String? {
        selectedSeason.map { markSeasonLabel($0, watched: seasonWatched) }
    }

    /// A long press's choice on the tab it was offered on: what the
    /// matching button does. Nothing when that tab no longer offers it (its
    /// season went off screen meanwhile).
    public func choose(_ choice: SeasonChoice, onTab tab: Int) async {
        guard seasonChoices(tab)?.items.contains(where: { $0.choice == choice }) == true else { return }
        switch choice {
        case .mark: await toggleSeasonWatched()
        case .request: requestSeason()
        case .search: await searchNow()
        case .monitor: await monitor()
        }
    }
}
