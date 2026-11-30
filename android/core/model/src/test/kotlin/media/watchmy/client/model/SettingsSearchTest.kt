package media.watchmy.client.model

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Search settings' matching. Its rules are shared with the web app's and the
 * Apple apps' searches (web/src/lib/settingsSearch.cases.json, whose `about`
 * says what a case holds): every case runs through [searchGroups] here and
 * must come back as the cases say, marks included. The tests after them
 * cover what the cases leave out.
 */
class SettingsSearchTest {
    private val shared: JsonObject = run {
        val path = System.getProperty("wmm.settingsSearchCases") ?: error("wmm.settingsSearchCases isn't set: core:model's build file points it at the shared cases")
        Json.parseToJsonElement(File(path).readText()).jsonObject
    }

    private val groups: List<SearchGroup> = shared["groups"]!!.jsonArray.map { g ->
        val o = g.jsonObject
        SearchGroup(
            id = o.string("id"),
            name = o.string("name"),
            words = o.strings("words"),
            items = o["items"]!!.jsonArray.map { it.jsonObject }.map { i ->
                SearchItem(i.string("id"), i.string("name"), i["heading"]?.jsonPrimitive?.content, i.strings("words"))
            },
        )
    }

    @Test
    fun `every shared case finds what the cases say`() {
        val cases = shared["cases"]!!.jsonArray.map { it.jsonObject }
        assertTrue("the cases are there", cases.isNotEmpty())
        for (case in cases) {
            val typed = case.string("typed")
            val why = "${Json.encodeToString(JsonElement.serializer(), case["typed"]!!)}: ${case.string("why")}"
            val result = searchGroups(groups, typed)
            assertEquals(why, case["groups"]!!.jsonArray.map(::expectedGroup), result.groups.map(::shape))
            assertEquals(why, case["count"]!!.jsonPrimitive.int, result.count)
        }
    }

    @Test
    fun `a mark is a run of the original text`() {
        // The parts put back together are the name, with the typed words marked where they are.
        val household = searchGroups(groups, "whats play").groups.single().items.single().name
        assertEquals(
            listOf(MarkedPart("Let everyone see ", false), MarkedPart("what’s", true), MarkedPart(" ", false), MarkedPart("play", true), MarkedPart("ing", false)),
            household.parts(),
        )
        assertEquals(listOf(MarkedPart("Intro", false)), Marked("Intro", emptyList()).parts())
        assertEquals(listOf(MarkedPart("Intro", true)), Marked("Intro", listOf(Mark(0, 5))).parts())
    }

    @Test
    fun `typed words are folded the way names are`() {
        assertEquals(listOf("audio", "sous", "titres"), typedWords("Audio & Sous-titres"))
        assertEquals(emptyList<String>(), typedWords("  "))
        assertEquals(listOf("wi", "fi"), typedWords("Wi-Fi"))
        assertEquals(listOf("cafe"), typedWords("CAFÉ"))
    }

    @Test
    fun `an accent in a name doesn't stop it being found, and the mark covers the accented letter`() {
        val hit = searchGroups(listOf(SearchGroup("g", "Résumé")), "resume").groups.single()
        assertEquals(listOf(Mark(0, 6)), hit.name.marks)
    }

    @Test
    fun `the count says one, or how many`() {
        assertEquals("1 result", resultCount(1))
        assertEquals("5 results", resultCount(5))
        assertEquals("0 results", resultCount(0))
    }

    private data class Shape(val id: String, val matched: Boolean, val name: List<Mark>, val line: Marked?, val items: List<Triple<String, List<Mark>, Marked?>>)

    private fun shape(g: GroupHit) = Shape(g.id, g.matched, g.name.marks, g.line, g.items.map { Triple(it.id, it.name.marks, it.line) })

    private fun expectedGroup(e: JsonElement): Shape {
        val o = e.jsonObject
        return Shape(
            o.string("id"),
            o["matched"]!!.jsonPrimitive.boolean,
            marks(o["name"]!!),
            line(o["line"]!!),
            o["items"]!!.jsonArray.map { it.jsonObject }.map { Triple(it.string("id"), marks(it["name"]!!), line(it["line"]!!)) },
        )
    }

    private fun marks(e: JsonElement): List<Mark> = e.jsonArray.map { m -> m.jsonArray.let { Mark(it[0].jsonPrimitive.int, it[1].jsonPrimitive.int) } }

    private fun line(e: JsonElement): Marked? = if (e is JsonNull) null else e.jsonObject.let { Marked(it.string("text"), marks(it["marks"]!!)) }

    private fun JsonObject.string(key: String) = this[key]!!.jsonPrimitive.content

    private fun JsonObject.strings(key: String) = (this[key] as? JsonArray)?.map { it.jsonPrimitive.content }.orEmpty()
}
