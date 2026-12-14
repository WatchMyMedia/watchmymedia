package media.watchmy.client.fake

import media.watchmy.client.model.AudioOption
import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ContinueItem
import media.watchmy.client.model.DeepLink
import media.watchmy.client.model.Download
import media.watchmy.client.model.DownloadState
import media.watchmy.client.model.EpisodeCard
import media.watchmy.client.model.EpisodeDetail
import media.watchmy.client.model.Hero
import media.watchmy.client.model.HomeData
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.LibrarySummary
import media.watchmy.client.model.LibraryTotals
import media.watchmy.client.model.MediaVersion
import media.watchmy.client.model.MovieDetail
import media.watchmy.client.model.OnlineSubtitle
import media.watchmy.client.model.OnlineSubtitles
import media.watchmy.client.model.EpisodeContext
import media.watchmy.client.model.Person
import media.watchmy.client.model.PlayRequest
import media.watchmy.client.model.PlaybackMode
import media.watchmy.client.model.PlaybackPlan
import media.watchmy.client.model.RelatedRowIds
import media.watchmy.client.model.ReviewScore
import media.watchmy.client.model.RowStyle
import media.watchmy.client.model.ScreenRow
import media.watchmy.client.model.SeasonDetail
import media.watchmy.client.model.SeasonSummary
import media.watchmy.client.model.ShowDetail
import media.watchmy.client.model.StreamVideo
import media.watchmy.client.model.SubtitleOption
import media.watchmy.client.model.Chapter
import media.watchmy.client.model.Trickplay
import media.watchmy.client.model.Trailer
import media.watchmy.client.model.WatchProgress
import media.watchmy.client.model.episodeCodeTitle

/**
 * The mockups' sample library (every title and name is fictional). Posters
 * are null, so cards draw their placeholder gradients; a handful of titles
 * carry a fictional backdrop ([backdrop]) so Home's row screens can be
 * judged on an emulator.
 */
object FakeData {
    /** The path of a fictional backdrop in the fakes' assets; [FakeLibraryRepository.imageUrl] turns it into an asset URL. */
    const val BACKDROPS = "/fake/backdrops/"

    fun backdrop(name: String): String = "$BACKDROPS$name.jpg"

    /** Which fictional backdrop a title carries; most carry none, as libraries without artwork don't. */
    private val backdrops = mapOf(
        "Harbor Lights" to "harbour", "The Quiet Meridian" to "meridian", "Saltmarsh" to "saltmarsh", "Northfield Precinct" to "precinct",
        "Orbital Decay" to "orbital", "Copperline" to "copperline", "Dead Reckoning Bay" to "reckoning", "The Paper Kite" to "papervkite",
        "Signal to Noise" to "orbital", "Ninety Fathoms" to "harbour",
    )

    private fun backdropFor(title: String): String? = backdrops[title]?.let(::backdrop)

    const val TV_LIBRARY = 2L
    const val MOVIE_LIBRARY = 1L
    private const val DAY = 86_400_000L

    /** Copperline: the show with missing episodes and Sonarr's states ([FakeArr]). */
    const val COPPERLINE = 105L

    /** The fake TMDB ID of a show or movie in this library. */
    fun tmdbId(id: Long): Long = 90_000 + id

    /** Today as an ISO date. */
    fun today(now: Long = System.currentTimeMillis()): String = day(now, 0)

    private data class S(val title: String, val year: Int, val seasons: Int, val q: String, val hdr: Boolean = false, val isNew: Boolean = false, val pct: Float? = null, val watched: Boolean = false, val status: String = "Returning Series", val genres: List<String> = listOf("Drama"), val cert: String = "TV-14")
    private data class M(val title: String, val year: Int, val q: String, val isNew: Boolean = false, val released: String, val genres: List<String> = listOf("Drama"), val runtime: Int = 112, val cert: String = "PG-13")

    private val showRows = listOf(
        S("Harbor Lights", 2022, 3, "4K", hdr = true, isNew = true, pct = .40f, genres = listOf("Drama", "Crime")),
        S("The Quiet Meridian", 2021, 2, "4K", hdr = true, pct = .55f, genres = listOf("Sci-Fi", "Drama")),
        S("Saltmarsh", 2024, 1, "1080p", pct = .85f),
        S("Northfield Precinct", 2024, 1, "1080p", isNew = true, genres = listOf("Crime"), cert = "TV-MA"),
        S("Orbital Decay", 2024, 1, "4K", hdr = true, isNew = true, genres = listOf("Sci-Fi")),
        S("Copperline", 2019, 4, "4K", pct = .12f),
        S("The Lantern House", 2020, 2, "1080p", watched = true, status = "Ended"),
        S("Westward Signals", 2016, 5, "1080p", watched = true, status = "Ended"),
        S("Glass Country", 2024, 1, "4K", hdr = true, genres = listOf("Documentary")),
        S("Midnight Cartography", 2018, 2, "1080p", genres = listOf("Animation"), cert = "TV-PG"),
        S("Hollow Pines", 2021, 3, "720p", pct = .70f, genres = listOf("Comedy")),
        S("Second Ascent", 2025, 1, "4K", hdr = true, genres = listOf("Documentary")),
        S("Ferrous", 2017, 3, "1080p", watched = true, status = "Ended"),
        S("The Narrow Hours", 2023, 2, "1080p"),
        S("Pale Water", 2015, 6, "1080p", watched = true, status = "Ended"),
        S("Kestrel Station", 2022, 2, "4K", genres = listOf("Sci-Fi")),
    )

    private val movieRows = listOf(
        M("Dead Reckoning Bay", 2026, "4K", isNew = true, released = "2026-09-26", genres = listOf("Thriller"), cert = "R"),
        M("The Paper Kite", 2026, "1080p", isNew = true, released = "2026-03-14"),
        M("Ninety Fathoms", 2026, "4K", released = "2026-08-08", genres = listOf("Adventure")),
        M("An Honest Winter", 2025, "1080p", released = "2025-12-05"),
        M("Signal to Noise", 2026, "4K", released = "2026-10-17", genres = listOf("Sci-Fi")),
        M("Low Tide at Carrow", 2024, "1080p", released = "2024-06-21"),
        M("The Archivist", 2023, "1080p", released = "2023-02-10", genres = listOf("Mystery")),
        M("Tin Sky", 2026, "720p", released = "2026-07-03", genres = listOf("Animation"), cert = "PG"),
        M("Cold Harbour Road", 2022, "4K", released = "2022-11-18", genres = listOf("Crime"), cert = "R"),
        M("A Lesser Moon", 2026, "1080p", released = "2026-05-22"),
    )

    /**
     * The review scores this server sends, worded as the real one words them, with
     * the four sources it chooses by default. Movies take turns: all four ("RT 92% ·
     * RT Audience 88% · IMDb 7.8 · Metacritic 73"), IMDb's alone, five (Letterboxd
     * added, which wraps the phone's line), and none (TMDB's star); shows the same
     * without five, since Letterboxd scores films only. Every movie and show also
     * has TMDB's own score worded the same way ([tmdb]), from its rating.
     */
    private object Reviews {
        fun rt(n: Int) = ReviewScore("tomatoes", "RT", "$n%", "Rotten Tomatoes, $n percent")
        fun audience(n: Int) = ReviewScore("popcorn", "RT Audience", "$n%", "Rotten Tomatoes audience, $n percent")
        fun imdb(v: Double) = tenth(v).let { ReviewScore("imdb", "IMDb", it, "IMDb, $it out of 10") }
        fun metacritic(n: Int) = ReviewScore("metacritic", "Metacritic", "$n", "Metacritic, $n out of 100")
        fun letterboxd(v: Double) = tenth(v).let { ReviewScore("letterboxd", "Letterboxd", it, "Letterboxd, $it out of 5") }
        fun tmdb(rating: Double?) = rating?.takeIf { it > 0 }?.let { tenth(it) }?.let { ReviewScore("tmdb", "TMDB", it, "The Movie Database, $it out of 10") }
        private fun tenth(v: Double) = String.format(java.util.Locale.ROOT, "%.1f", v)

        fun movie(i: Int): List<ReviewScore> {
            val d = i / 4
            val four = listOf(rt(92 - 5 * d), audience(88 - 4 * d), imdb(7.8 - .3 * d), metacritic(73 - 6 * d))
            return when (i % 4) {
                0 -> four
                1 -> listOf(imdb(7.1 - .2 * d))
                2 -> four + letterboxd(4.1 - .2 * d)
                else -> emptyList()
            }
        }

        fun show(i: Int): List<ReviewScore> {
            val d = i / 3
            return when (i % 3) {
                0 -> listOf(rt(96 - 4 * d), audience(91 - 3 * d), imdb(8.4 - .2 * d), metacritic(81 - 5 * d))
                1 -> listOf(imdb(8.4 - .2 * d))
                else -> emptyList()
            }
        }
    }

    val shows: List<BrowseItem> = showRows.mapIndexed { i, s ->
        BrowseItem(
            kind = ItemKind.Show, id = 100L + i, libraryId = TV_LIBRARY, title = s.title, year = s.year,
            overview = "A storm closes the harbour for the first time in forty years, and the town has one night to find out who moved the channel markers.",
            genres = s.genres, rating = 7.0 + (i % 20) / 10.0, posterPath = null, backdropPath = backdropFor(s.title), quality = s.q, hdr = s.hdr,
            isNew = s.isNew, subtitle = "${s.year} · ${s.seasons} season${if (s.seasons > 1) "s" else ""}", watched = s.watched,
            progress = s.pct, episodeCount = s.seasons * 8, runtimeMin = null, releaseDate = null,
            contentRating = s.cert, seasonCount = s.seasons,
            unwatchedCount = if (s.watched) 0 else ((1f - (s.pct ?: 0f)) * s.seasons * 8).toInt().coerceAtLeast(1),
            newEpisodeCount = if (s.isNew) 1 else 0,
            nextAirDate = if (s.status == "Ended") null else nextThursday(),
            addedAtMs = System.currentTimeMillis() - (i + 1) * 9 * 3_600_000L,
            leadRating = Reviews.show(i).firstOrNull(),
        )
    }

    val movies: List<BrowseItem> = movieRows.mapIndexed { i, m ->
        BrowseItem(
            kind = ItemKind.Movie, id = 500L + i, libraryId = MOVIE_LIBRARY, title = m.title, year = m.year,
            overview = "A salvage crew finds a ship that sank twice, and only one of them remembers the first time.",
            genres = m.genres, rating = 6.5 + (i % 30) / 10.0, posterPath = null, backdropPath = backdropFor(m.title), quality = m.q, hdr = m.q == "4K",
            isNew = m.isNew, subtitle = null, watched = i == 6, progress = if (i == 1) .66f else null, episodeCount = null,
            runtimeMin = m.runtime, releaseDate = m.released, contentRating = m.cert,
            addedAtMs = System.currentTimeMillis() - (i + 1) * 7 * 3_600_000L,
            leadRating = Reviews.movie(i).firstOrNull(),
        )
    }

    /** The next Thursday's date, when the fake returning shows air: "New episode Thursday". */
    private fun nextThursday(now: Long = System.currentTimeMillis()): String {
        val today = java.time.Instant.ofEpochMilli(now).atZone(java.time.ZoneId.systemDefault()).toLocalDate()
        val ahead = (java.time.DayOfWeek.THURSDAY.value - today.dayOfWeek.value + 7) % 7
        return today.plusDays(if (ahead == 0) 7L else ahead.toLong()).toString()
    }

    /** The fake cast's TMDB person ids; Imogen Vale is in Ninety Fathoms alone, the person with one title. */
    const val INES_VARGA = 7001L
    const val TOMAS_REYES = 7002L
    const val ADAEZE_BELL = 7003L
    const val HOLLIS_KADE = 7101L
    const val MIRA_OKONJO = 7102L
    const val IMOGEN_VALE = 7103L

    private val showCast = listOf(Person("Ines Varga", "Maren Holt", null, INES_VARGA), Person("Tomas Reyes", "Harbourmaster", null, TOMAS_REYES), Person("Adaeze Bell", "Wren", null, ADAEZE_BELL))

    private fun movieCast(id: Long): List<Person> = listOf(Person("Hollis Kade", "Captain Ruth Abernathy", null, HOLLIS_KADE), Person("Mira Okonjo", "Dov", null, MIRA_OKONJO)) +
        listOfNotNull(Person("Imogen Vale", "Tess Arden", null, IMOGEN_VALE).takeIf { id == NINETY_FATHOMS })

    /** Ninety Fathoms, the movie Imogen Vale is in. */
    const val NINETY_FATHOMS = 502L

    /** A person's titles here, as the server's people call answers: every show for the show cast, every movie for the movie cast. */
    fun person(personId: Long): media.watchmy.client.model.PersonPage? {
        val inShows = showCast.firstOrNull { it.personId == personId }
        val inMovies = movieCast(NINETY_FATHOMS).firstOrNull { it.personId == personId }
        val who = inShows ?: inMovies ?: return null
        val movies = if (inMovies == null) emptyList() else movies.filter { personId != IMOGEN_VALE || it.id == NINETY_FATHOMS }
        val shows = if (inShows == null) emptyList() else shows.take(6)
        return media.watchmy.client.model.PersonPage(
            personId, who.name, null,
            movies = movies.sortedByDescending { it.year }.map { media.watchmy.client.model.PersonTitle(it.copy(tmdbId = tmdbId(it.id)), who.role) },
            shows = shows.sortedByDescending { it.year }.map { media.watchmy.client.model.PersonTitle(it.copy(tmdbId = tmdbId(it.id)), who.role) },
        )
    }

    /** The fake episode's seek thumbnails: 52 minutes, a tile every 10 s, four sheets ([FakeSeekThumbnails] draws them). */
    val trickplay = Trickplay(10_000, 320, 180, 10, 10, 312, 4, "fake://trickplay/9101/{sheet}.jpg")

    /** The fake episode's chapters, the one after the intro and the last at the final credits. */
    val chapters = listOf(
        Chapter(0, "Previously"),
        Chapter(105_000, "The storm warning"),
        Chapter(545_000, "Night shift"),
        Chapter(1_060_000, "The lighthouse"),
        Chapter(1_575_000, "The night the harbour lights went out over Kestrel Point"),
        Chapter(2_090_000, "Below deck"),
        Chapter(2_600_000, "Ebb tide"),
        Chapter(2_970_000, "Credits"),
    )

    /** What an OpenSubtitles search finds for the fake episode. */
    val onlineSubtitles = OnlineSubtitles(
        results = listOf(
            OnlineSubtitle("9001", "en", "English", "Harbor.Lights.S03E07.2160p.WEB.H265", hashMatch = true, hearingImpaired = false, forced = false, aiTranslated = false, downloads = 412),
            OnlineSubtitle("9002", "en", "English", "Harbor.Lights.S03E07.1080p.WEB.H264", hashMatch = false, hearingImpaired = true, forced = false, aiTranslated = false, downloads = 980),
            OnlineSubtitle("9003", "es", "Spanish", "Harbor.Lights.S03E07.720p.HDTV", hashMatch = false, hearingImpaired = false, forced = false, aiTranslated = false, downloads = 120),
            OnlineSubtitle("9004", "pt-br", "Portuguese (Brazil)", "Harbor.Lights.S03E07.1080p.WEB", hashMatch = false, hearingImpaired = false, forced = false, aiTranslated = true, downloads = 64),
        ),
        canDownload = true,
        remaining = 18,
    )

    val continueWatching = listOf(
        ContinueItem(ContinueItem.Kind.Episode, "The Quiet Meridian", "S02 E04 · Drift", null, backdrop("meridian"), null, 9001, null, 101, 2004, 2, 4, 28 * 60_000L, 51 * 60_000L),
        ContinueItem(ContinueItem.Kind.Movie, "Dead Reckoning Bay", null, null, backdrop("reckoning"), null, 9002, 500, null, null, null, null, 31 * 60_000L, 103 * 60_000L),
        ContinueItem(ContinueItem.Kind.Episode, "Saltmarsh", "S01 E09 · Undertow", null, backdrop("saltmarsh"), null, 9003, null, 102, 3009, 1, 9, 45 * 60_000L, 53 * 60_000L),
        ContinueItem(ContinueItem.Kind.Episode, "Copperline", "S04 E01 · Slag", null, backdrop("copperline"), null, 9004, null, 105, 6401, 4, 1, 6 * 60_000L, 47 * 60_000L),
        ContinueItem(ContinueItem.Kind.Movie, "The Paper Kite", null, null, backdrop("papervkite"), null, 9005, 501, null, null, null, null, 66 * 60_000L, 100 * 60_000L),
    ).mapIndexed { i, c ->
        // What a server at the redesign's level adds: the rating, two lines about it, the TMDB id, and when it was played.
        val id = c.movieId ?: c.showId ?: 0
        c.copy(
            contentRating = if (c.kind == ContinueItem.Kind.Movie) movieRows.getOrNull((id - 500).toInt())?.cert else showRows.getOrNull((id - 100).toInt())?.cert,
            overview = "The ferry runs late on the last crossing of the night, and one passenger on the car deck was never on the manifest.",
            tmdbId = tmdbId(id),
            updatedAtMs = System.currentTimeMillis() - (i + 1) * 3 * 3_600_000L,
        )
    }

    /**
     * What a server at [media.watchmy.client.model.NEXT_UP_API_LEVEL] adds to
     * Continue watching: Northfield Precinct's next episode, and Hollow Pines'
     * new season, whose show was caught up; each plays from the start. Their
     * episodes and files are [season]'s.
     */
    val nextUp = listOf(
        ContinueItem(ContinueItem.Kind.Episode, "Northfield Precinct", "S01 E04 · Undertow", null, backdrop("precinct"), null, 19614, null, 103, 103014, 1, 4, 0, 52 * 60_000L, next = true),
        ContinueItem(ContinueItem.Kind.Episode, "Hollow Pines", "S02 E01 · Low Water", null, null, null, 20321, null, 110, 110021, 2, 1, 0, 49 * 60_000L, next = true, isNew = true),
    ).mapIndexed { i, c ->
        c.copy(
            contentRating = showRows[(c.showId!! - 100).toInt()].cert,
            overview = "The harbour is closed, and the ferry is two hours out.",
            tmdbId = tmdbId(c.showId!!),
            // Between the cards partway, so the row mixes the two.
            updatedAtMs = System.currentTimeMillis() - (i * 5 + 2) * 3_600_000L,
        )
    }

    /** Episode IDs follow [season]'s (show × 1000 + season × 10 + episode), so a card opens its episode. */
    fun recentlyAired(now: Long) = listOf(
        EpisodeCard(100037, 100, "Harbor Lights", 3, 7, "The Long Dark", "A storm closes the harbour for the first time in forty years, and Maren has one night to find out who moved the channel markers before the ferry comes in.", day(now, -1), null, null, backdrop("harbour"), true, 9101, true),
        EpisodeCard(103013, 103, "Northfield Precinct", 1, 3, "Night Court", "", day(now, -2), null, null, backdrop("precinct"), true, 9102, true),
        EpisodeCard(101026, 101, "The Quiet Meridian", 2, 6, "Drift", "", day(now, -3), null, null, backdrop("meridian"), true, 9103, false),
        EpisodeCard(105042, 105, "Copperline", 4, 2, "Slag", "", day(now, -4), null, null, backdrop("copperline"), false, null, false),
        EpisodeCard(108016, 108, "Glass Country", 1, 6, "Kiln", "", day(now, -5), null, null, null, true, 9105, false, watched = true),
    )

    fun home(now: Long = System.currentTimeMillis()) = HomeData(
        hero = Hero(
            Hero.Kind.Episode, "New episode · aired yesterday", "Harbor Lights", "S03 E07 · The Long Dark · 52 min",
            "A storm closes the harbour for the first time in forty years, and Maren has one night to find out who moved the channel markers before the ferry comes in.",
            backdrop("harbour"), null, 100, null, 100037, 9101, contentRating = "TV-14", quality = "4K", hdr = true,
        ),
        continueWatching = continueWatching,
        recentlyAddedShows = shows.take(10).mapIndexed { i, s ->
            // What arrived, as the server says it; when it arrived is addedAtMs.
            val subtitle = listOf("S03 E07", "Season 1", "S02 E10", "Complete series", "S01 E05")[i % 5]
            // A card for one episode names it, as the server does, when the fake show has it (show × 1000 + season × 10 + episode).
            val one = Regex("""S(\d+) E(\d+)""").find(subtitle)?.destructured?.let { (se, ep) -> se.toInt() to ep.toInt() }
                ?.takeIf { (se, ep) -> se <= showRows[i].seasons && ep <= 8 }
            s.copy(subtitle = subtitle, episodeId = one?.let { (se, ep) -> s.id * 1000 + se * 10 + ep }, episodeSeason = one?.first)
        },
        recentlyAired = recentlyAired(now),
        recentlyAddedMovies = movies,
        recentlyReleased = movies.sortedByDescending { it.releaseDate }.take(6),
        totals = LibraryTotals(movies = 214, shows = 142, episodes = 3418, files = 3632, totalSizeBytes = 18_400_000_000_000L),
        lastScannedAtMs = now - 12 * 60_000L,
        movieLibraryId = MOVIE_LIBRARY,
        tvLibraryId = TV_LIBRARY,
    )

    fun show(id: Long, arr: FakeArr? = null, user: String? = "Sam"): ShowDetail {
        val s = shows.firstOrNull { it.id == id } ?: shows.first()
        if (s.id == COPPERLINE) return copperline(s, arr ?: FakeArr(), user)
        val seasonCount = (s.subtitle?.substringAfter("· ")?.substringBefore(" ")?.toIntOrNull()) ?: 1
        return ShowDetail(
            id = s.id, libraryId = s.libraryId, title = s.title, year = s.year, overview = s.overview, status = if (s.watched) "Ended" else "Returning Series",
            genres = s.genres, rating = s.rating, posterPath = null, backdropPath = s.backdropPath, quality = s.quality, hdr = s.hdr,
            seasons = (1..seasonCount).map { n -> SeasonSummary(s.id * 100 + n, n, "Season $n", "", "${s.year!! + n - 1}-09-14", null, 8, 8, if (n < seasonCount) 8 else 4) },
            totalEpisodes = seasonCount * 8, episodesOnDisk = seasonCount * 8, totalSizeBytes = seasonCount * 8 * 2_400_000_000L,
            nextAirDate = if (s.watched) null else "2026-11-05", nextUp = NextUpFor(s, seasonCount),
            cast = showCast,
            contentRating = showRows.getOrNull((s.id - 100).toInt())?.cert,
            tmdbId = tmdbId(s.id),
            ratings = Reviews.show((s.id - 100).toInt()),
            tmdbRating = Reviews.tmdb(s.rating),
        )
    }

    /**
     * Copperline as Sonarr has it: seasons 1–3 whole, season 4 with five
     * missing episodes in the boards' states, and season 5, not aired, asked
     * for by Alex.
     */
    private fun copperline(s: BrowseItem, arr: FakeArr, user: String?): ShowDetail {
        val now = System.currentTimeMillis()
        val gone = { n: Int -> arr.deleted.count { it / 10 % 100 == n.toLong() } }
        val seasons = (1..3).map { n -> SeasonSummary(s.id * 100 + n, n, "Season $n", "", "${2018 + n}-09-14", null, 8, 8 - gone(n), 8 - gone(n), monitored = true) } + listOf(
            SeasonSummary(s.id * 100 + 4, 4, "Season 4", "", "2026-09-10", null, 10, COPPERLINE_S4_HAVE.size - gone(4), 2, monitored = true, request = arr.seasonRequest(s.id, 4, user)),
            SeasonSummary(s.id * 100 + 5, 5, "Season 5", "", day(now, 9), null, 8, 0, 0, monitored = true, request = arr.seasonRequest(s.id, 5, user)),
        )
        return ShowDetail(
            id = s.id, libraryId = s.libraryId, title = s.title, year = s.year, overview = s.overview, status = "Returning Series",
            genres = s.genres, rating = s.rating, posterPath = null, backdropPath = s.backdropPath, quality = s.quality, hdr = s.hdr,
            seasons = seasons, totalEpisodes = seasons.sumOf { it.episodeCount }, episodesOnDisk = seasons.sumOf { it.availableCount },
            totalSizeBytes = seasons.sumOf { it.availableCount } * 2_400_000_000L, nextAirDate = day(now, 2),
            nextUp = media.watchmy.client.model.NextUp(s.id * 1000 + 45, 4, 5, "The Long Dark", 9200 + s.id),
            cast = showCast.take(2),
            contentRating = "TV-14", tmdbId = tmdbId(s.id), managedBy = "Sonarr",
            ratings = Reviews.show((s.id - 100).toInt()),
            tmdbRating = Reviews.tmdb(s.rating),
        )
    }

    /** Season 4's episodes on disk; the rest are missing, each in one of the boards' states. */
    private val COPPERLINE_S4_HAVE = setOf(1, 3, 5, 7, 8)

    /** Why a missing episode of Copperline is missing, after what Search now and Monitor changed. */
    private fun EpisodeDetail.missingState(arr: FakeArr, now: Long): EpisodeDetail {
        val key = season * 100 + number
        return when {
            key in arr.searched -> copy(monitored = true, download = Download(DownloadState.Queued, 0f))
            key == 402 -> copy(download = Download(DownloadState.Downloading, 0.45f, now + 12 * 60_000L))
            key == 406 -> copy(download = Download(DownloadState.Failed, 0.8f, message = "Not an upgrade for existing episode file(s)"))
            else -> copy(monitored = arr.monitored[key] ?: (key != 404))
        }
    }

    /** A library's counts as the server gives them, from the fake rows. */
    fun summary(libraryId: Long): LibrarySummary {
        val all = if (libraryId == MOVIE_LIBRARY) movies else shows
        return LibrarySummary(
            items = all.size, episodes = all.sumOf { it.episodeCount ?: 0 }, continuing = showRows.count { libraryId != MOVIE_LIBRARY && it.status != "Ended" },
            unmatched = 0, totalSizeBytes = if (libraryId == MOVIE_LIBRARY) 2_100_000_000_000L else 16_300_000_000_000L,
        )
    }

    /**
     * How a movie's versions would play on a device that plays HEVC and AAC
     * but not TrueHD: the 4K remux converts its audio, the 1080p file plays
     * as it is.
     */
    fun plan(fileId: Long): PlaybackPlan? = when {
        movies.any { fileId == 9400 + it.id } ->
            PlaybackPlan(fileId, PlaybackMode.AudioTranscode, StreamVideo(3840, 2160, "Dolby Vision"), null, "AAC", 6, listOf("client cannot decode truehd audio"))
        movies.any { fileId == 9500 + it.id } -> PlaybackPlan(fileId, PlaybackMode.Direct, StreamVideo(1920, 1080, null), null, null, null)
        else -> null
    }

    private fun NextUpFor(s: BrowseItem, seasons: Int) = if (s.watched) null else media.watchmy.client.model.NextUp(s.id * 1000 + seasons * 10 + 5, seasons, 5, "The Long Dark", 9200 + s.id)

    fun season(showId: Long, number: Int, arr: FakeArr? = null, user: String? = "Sam"): SeasonDetail {
        if (showId == COPPERLINE) return copperlineSeason(number, arr ?: FakeArr(), user)
        val show = show(showId)
        val summary = show.seasons.firstOrNull { it.number == number } ?: show.seasons.first()
        val titles = listOf("Low Water", "The Ferryman", "Markers", "Undertow", "The Long Dark", "Squall Line", "Lantern Rock", "High Water")
        val episodes = (1..summary.episodeCount).map { e ->
            val watched = e <= summary.watchedCount
            EpisodeDetail(
                id = showId * 1000 + number * 10 + e, season = summary.number, number = e, title = titles[(e - 1) % titles.size],
                overview = "The harbour is closed, and the ferry is two hours out.", airDate = "2026-10-${(e + 10).toString().padStart(2, '0')}",
                stillPath = null, runtimeMin = 48 + e % 6, rating = 7.8, hasFile = true, aired = true, isNew = e == summary.episodeCount,
                versions = listOf(MediaVersion(9300 + showId * 100 + number * 10 + e, "${show.title} - S0${number}E0$e.mkv", 2_400_000_000L, "MKV", "hevc", 3840, 2160, "hdr10", "EAC3 5.1 · English", (48 + e % 6) * 60_000L)),
                watch = when {
                    watched -> WatchProgress(0, 50 * 60_000L, true)
                    e == summary.watchedCount + 1 -> WatchProgress(21 * 60_000L, 50 * 60_000L, false)
                    else -> null
                },
            )
        }
        return SeasonDetail(show.id, show.title, summary, episodes)
    }

    private fun copperlineSeason(number: Int, arr: FakeArr, user: String?): SeasonDetail {
        val now = System.currentTimeMillis()
        val show = show(COPPERLINE, arr, user)
        val summary = show.seasons.firstOrNull { it.number == number } ?: show.seasons.first()
        val titles = listOf("Low Water", "Slag", "Markers", "Undertow", "The Long Dark", "Squall Line", "Lantern Rock", "High Water", "Ballast", "Slack Tide")
        val episodes = (1..summary.episodeCount).map { e ->
            val have = (number < 4 || (number == 4 && e in COPPERLINE_S4_HAVE)) && COPPERLINE * 1000 + number * 10 + e !in arr.deleted
            val aired = number < 5 && !(number == 4 && e == 10)
            val airDate = when {
                number == 5 -> day(now, 9 + (e - 1) * 7)
                number == 4 && e == 10 -> day(now, 4)
                number == 4 -> day(now, -7 * (10 - e))
                else -> "${2018 + number}-10-${(e + 10).toString().padStart(2, '0')}"
            }
            val base = EpisodeDetail(
                id = COPPERLINE * 1000 + number * 10 + e, season = number, number = e, title = titles[(e - 1) % titles.size],
                overview = "The yard takes on a hull nobody ordered, and the deposit traces back to an account the council closed years ago.",
                airDate = airDate, stillPath = null, runtimeMin = 46 + e % 5, rating = 7.6, hasFile = have, aired = aired, isNew = number == 4 && e == 8,
                versions = if (have) listOf(MediaVersion(9300 + COPPERLINE * 100 + number * 10 + e, "Copperline - S0${number}E${e.toString().padStart(2, '0')}.mkv", 2_100_000_000L, "MKV", "hevc", 1920, 1080, null, "EAC3 5.1 · English", (46 + e % 5) * 60_000L)) else emptyList(),
                watch = if (have && (number < 4 || e <= 3)) WatchProgress(0, 48 * 60_000L, true) else null,
                monitored = true,
                request = if (have) null else summary.request,
            )
            if (have) base else base.missingState(arr, now)
        }
        return SeasonDetail(show.id, show.title, summary, episodes)
    }

    fun movie(id: Long): MovieDetail {
        val m = movies.firstOrNull { it.id == id } ?: movies.first()
        return MovieDetail(
            id = m.id, libraryId = m.libraryId, title = m.title, year = m.year, tagline = "Some wrecks want to be found.", overview = m.overview,
            releaseDate = m.releaseDate, runtimeMin = m.runtimeMin, genres = m.genres, rating = m.rating, posterPath = null, backdropPath = m.backdropPath,
            quality = m.quality, hdr = m.hdr,
            versions = listOf(
                MediaVersion(
                    9400 + m.id, "${m.title} (${m.year}) - 2160p Remux.mkv", 61_000_000_000L, "MKV", "hevc", 3840, 2160, "Dolby Vision", "TrueHD 7.1 · English", (m.runtimeMin ?: 110) * 60_000L,
                    dvProfile = 8,
                    addedAtMs = System.currentTimeMillis() - (m.id - 495) * 9 * 86_400_000L,
                    audio = listOf(
                        AudioOption(1, "English · TrueHD 7.1 (Default)", "eng", true),
                        AudioOption(2, "English · AC3 5.1", "eng", false),
                        AudioOption(3, "English · AAC Stereo · Commentary", "eng", false),
                        AudioOption(4, "French · AC3 5.1", "fre", false),
                    ),
                    subtitles = listOf(
                        SubtitleOption("s5", "English", "eng", forced = false, burnInOnly = false, format = "SRT"),
                        SubtitleOption("s6", "English · SDH", "eng", forced = false, burnInOnly = false, format = "SRT"),
                        SubtitleOption("s7", "English", "eng", forced = false, burnInOnly = true, format = "PGS"),
                        SubtitleOption("s8", "French (Forced)", "fre", forced = true, burnInOnly = false, format = "ASS"),
                    ),
                ),
                MediaVersion(
                    9500 + m.id, "${m.title} (${m.year}) - 1080p.mp4", 9_800_000_000L, "MP4", "h264", 1920, 1080, null, "AAC 5.1 · English", (m.runtimeMin ?: 110) * 60_000L,
                    addedAtMs = System.currentTimeMillis() - (m.id - 495) * 30 * 86_400_000L,
                    audio = listOf(AudioOption(1, "English · AAC 5.1 (Default)", "eng", true)),
                    subtitles = listOf(SubtitleOption("s2", "English", "eng", forced = false, burnInOnly = false, format = "TX3G")),
                ),
            ),
            cast = movieCast(m.id),
            watch = m.progress?.let { WatchProgress((it * (m.runtimeMin ?: 100) * 60_000L).toLong(), (m.runtimeMin ?: 100) * 60_000L, false, System.currentTimeMillis() - 2 * 86_400_000L) }
                ?: if (m.watched) WatchProgress(0, (m.runtimeMin ?: 100) * 60_000L, true, System.currentTimeMillis() - 12 * 86_400_000L) else null,
            contentRating = movieRows.getOrNull((m.id - 500).toInt())?.cert,
            tmdbId = tmdbId(m.id),
            trailers = trailers(m.id),
            ratings = Reviews.movie((m.id - 500).toInt()),
            tmdbRating = Reviews.tmdb(m.rating),
        )
    }

    /**
     * The movies' trailers: Dead Reckoning Bay's are on
     * YouTube, The Paper Kite's is a file, and the rest have none. The YouTube
     * ones are Blender Studio's own uploads of its open movies Spring and
     * Charge (Creative Commons), standing in for trailers.
     */
    fun trailers(movieId: Long): List<Trailer> = when (movieId) {
        500L -> listOf(Trailer.YouTube("Official Trailer", "WhWc3b3KhnY"), Trailer.YouTube("Teaser", "UXqq0ZvbOnk"))
        501L -> listOf(Trailer.File("Trailer", TRAILER_FILE, 151_000))
        else -> emptyList()
    }

    /** The Paper Kite's trailer file. */
    const val TRAILER_FILE = 9601L

    /** The one fictional TMDB collection in the library, in release order: Cold Harbour Road, Low Tide at Carrow, Dead Reckoning Bay. */
    val carrowCollection = listOf(508L, 505L, 500L)

    const val COLLECTION_NAME = "The Carrow Coast Collection"

    /** Tin Sky and Midnight Cartography: nothing in the library is like them, so their pages end as they always have. */
    val unlike = setOf(507L, 109L)

    /**
     * The rows at the end of a movie's page, as the server sends them:
     * the collection's other films in release order,
     * then More like this, those sharing a genre first, without the
     * collection's; none for a title nothing is like.
     */
    fun movieRelated(id: Long): List<ScreenRow> {
        if (id in unlike || movies.none { it.id == id }) return emptyList()
        val genres = movies.first { it.id == id }.genres
        val collection = if (id in carrowCollection) carrowCollection.filter { it != id }.map { m -> movies.first { it.id == m } } else emptyList()
        val similar = movies.filter { it.id != id && it.id !in unlike && it !in collection }.sortedByDescending { m -> m.genres.count { it in genres } }
        return listOfNotNull(
            collection.takeIf { it.isNotEmpty() }?.let { ScreenRow(RelatedRowIds.COLLECTION, RowStyle.Poster, COLLECTION_NAME, items = it) },
            similar.takeIf { it.size >= 3 }?.let { ScreenRow(RelatedRowIds.SIMILAR, RowStyle.Poster, "More like this", items = it.take(20)) },
        )
    }

    /** The row at the end of a show's page: More like this, shows sharing a genre first; none for a show nothing is like. */
    fun showRelated(id: Long): List<ScreenRow> {
        if (id in unlike || shows.none { it.id == id }) return emptyList()
        val genres = shows.first { it.id == id }.genres
        val similar = shows.filter { it.id != id && it.id !in unlike }.sortedByDescending { s -> s.genres.count { it in genres } }.take(12)
        return listOf(ScreenRow(RelatedRowIds.SIMILAR, RowStyle.Poster, "More like this", items = similar))
    }

    /** Names a file the way the server's records would, for a bare play link. */
    fun playRequest(fileId: Long, now: Long = System.currentTimeMillis()): PlayRequest {
        continueWatching.firstOrNull { it.fileId == fileId }?.let { item ->
            val context = item.showId?.let { id -> item.season?.let { season -> EpisodeContext(id, season) } }
            return PlayRequest(fileId, title = item.title, subtitle = item.subtitle, episodeContext = context)
        }
        recentlyAired(now).firstOrNull { it.fileId == fileId }?.let {
            return PlayRequest(fileId, title = it.showTitle, subtitle = episodeCodeTitle(it.season, it.episode, it.title), episodeContext = EpisodeContext(it.showId, it.season))
        }
        movies.firstOrNull { fileId == 9400 + it.id || fileId == 9500 + it.id }?.let { return PlayRequest(fileId, title = it.title, subtitle = it.year?.toString()) }
        shows.forEach { show ->
            show(show.id).seasons.forEach { summary ->
                val episode = season(show.id, summary.number).episodes.firstOrNull { ep -> ep.versions.any { it.fileId == fileId } }
                if (episode != null) return PlayRequest(fileId, title = show.title, subtitle = episodeCodeTitle(episode.season, episode.number, episode.title), episodeContext = EpisodeContext(show.id, episode.season))
            }
        }
        return PlayRequest(fileId, title = "")
    }

    /** The page that shows a file, as the server's records would say ([media.watchmy.client.model.LibraryRepository.filePage]). */
    fun filePage(fileId: Long, now: Long = System.currentTimeMillis()): DeepLink? {
        continueWatching.firstOrNull { it.fileId == fileId }?.let { item ->
            item.movieId?.let { return DeepLink.Movie(it) }
            item.showId?.let { return DeepLink.Show(it, item.season, item.episodeId) }
        }
        recentlyAired(now).firstOrNull { it.fileId == fileId }?.let { return DeepLink.Show(it.showId, it.season, it.episodeId) }
        movies.firstOrNull { fileId == 9400 + it.id || fileId == 9500 + it.id }?.let { return DeepLink.Movie(it.id) }
        shows.forEach { show ->
            show(show.id).seasons.forEach { summary ->
                val episode = season(show.id, summary.number).episodes.firstOrNull { ep -> ep.versions.any { it.fileId == fileId } }
                if (episode != null) return DeepLink.Show(show.id, episode.season, episode.id)
            }
        }
        return null
    }

    private fun day(now: Long, offsetDays: Int): String {
        val c = java.util.Calendar.getInstance().apply { timeInMillis = now + offsetDays * DAY }
        return "%04d-%02d-%02d".format(c.get(java.util.Calendar.YEAR), c.get(java.util.Calendar.MONTH) + 1, c.get(java.util.Calendar.DAY_OF_MONTH))
    }
}
