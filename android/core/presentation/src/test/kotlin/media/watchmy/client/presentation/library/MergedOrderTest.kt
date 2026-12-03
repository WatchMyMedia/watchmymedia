package media.watchmy.client.presentation.library

import media.watchmy.client.model.BrowseItem
import media.watchmy.client.model.ItemKind
import media.watchmy.client.model.ItemSort
import org.junit.Assert.assertEquals
import org.junit.Test

/** Titles from several servers compare as each server sorted them. */
class MergedOrderTest {
    private fun item(id: Long, title: String, sortTitle: String? = null) = BrowseItem(
        kind = ItemKind.Movie, id = id, libraryId = 1, title = title, year = null, overview = "", genres = emptyList(),
        rating = null, posterPath = null, backdropPath = null, quality = null, hdr = false, isNew = false, subtitle = null,
        watched = false, progress = null, episodeCount = null, runtimeMin = null, releaseDate = null, sortTitle = sortTitle,
    )

    private fun sorted(vararg items: BrowseItem) = items.sortedWith(MergedPages.valueOrder(ItemSort.Title)).map { it.title }

    @Test fun `a server's sort title wins, as typed`() {
        // One server keeps The, A and An; another has an admin's sort title.
        assertEquals(
            listOf("Marigold", "Northbound", "The Night Desk", "Tidewater"),
            sorted(item(1, "The Night Desk", "The Night Desk"), item(2, "Tidewater", "Tidewater"), item(3, "Northbound", "Northbound"), item(4, "Marigold", "Marigold")),
        )
        assertEquals(listOf("Northbound", "Marigold"), sorted(item(1, "Northbound", "A Northbound"), item(2, "Marigold", "Marigold")))
    }

    @Test fun `an older server's titles leave the article out`() {
        assertEquals(listOf("The Avengers", "Brazil", "Casablanca"), sorted(item(1, "Casablanca"), item(2, "Brazil"), item(3, "The Avengers")))
        assertEquals("night desk", MergedPages.sortKey(item(1, "The Night Desk")))
        assertEquals("the night desk", MergedPages.sortKey(item(1, "The Night Desk", "The Night Desk")))
    }
}
