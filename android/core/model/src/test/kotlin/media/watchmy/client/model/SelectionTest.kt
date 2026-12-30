package media.watchmy.client.model

import java.io.File
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * A page's selection. Its rules are the web app's and the Apple apps' too:
 * the cases in web/src/lib/selection.cases.json (whose `about` says what a
 * case holds) are the web app's, read from its folder, and every one runs
 * through [Selection] here. The tests after them cover what the cases leave
 * out.
 */
class SelectionTest {
    private val shared: JsonObject = run {
        val path = System.getProperty("wmm.selectionCases") ?: error("wmm.selectionCases isn't set: core:model's build file points it at the shared cases")
        Json.parseToJsonElement(File(path).readText()).jsonObject
    }

    @Test
    fun `every shared case ends as the cases say`() {
        val cases = shared["cases"]!!.jsonArray.map { it.jsonObject }
        assertTrue("the cases are there", cases.isNotEmpty())
        for (case in cases) {
            val why = case["name"]!!.jsonPrimitive.content
            var listed = case["listed"]?.jsonArray?.map { it.jsonPrimitive.content }
                ?: List(case["listedCount"]!!.jsonPrimitive.int) { "t$it" }
            var sel = Selection<String>()
            for (step in case["steps"]!!.jsonArray.map { it.jsonObject }) {
                sel = when {
                    "tick" in step -> sel.tick(step["tick"]!!.jsonPrimitive.content)
                    "range" in step -> sel.extendTo(step["range"]!!.jsonPrimitive.content, listed)
                    "all" in step -> sel.selectAll(listed)
                    "list" in step -> {
                        listed = step["list"]!!.jsonArray.map { it.jsonPrimitive.content }
                        sel.keepListed(listed)
                    }
                    else -> error("$why: a step this test doesn't know: $step")
                }
            }
            case["picked"]?.let { assertEquals(why, it.jsonArray.map { k -> k.jsonPrimitive.content }, sel.keys) }
            case["anchor"]?.let { assertEquals(why, it.jsonPrimitive.content, sel.anchor) }
            case["pickedCount"]?.let { assertEquals(why, it.jsonPrimitive.int, sel.size) }
            case["firstPicked"]?.let { assertEquals(why, it.jsonPrimitive.content, sel.keys.first()) }
            case["lastPicked"]?.let { assertEquals(why, it.jsonPrimitive.content, sel.keys.last()) }
            case["full"]?.let { assertEquals(why, it.jsonPrimitive.boolean, sel.full) }
        }
    }

    @Test
    fun `nothing left out keeps the same selection`() {
        val sel = Selection<Long>().tick(1).tick(2)
        assertSame(sel, sel.keepListed(listOf(1L, 2L, 3L)))
    }

    @Test
    fun `select all has nothing left once every title listed is ticked`() {
        val listed = listOf("a", "b")
        assertFalse(Selection<String>().tick("a").allPicked(listed))
        assertTrue(Selection<String>().selectAll(listed).allPicked(listed))
    }

    @Test
    fun `a title not listed changes nothing in a range`() {
        val sel = Selection<String>().tick("a")
        assertSame(sel, sel.extendTo("z", listOf("a", "b")))
    }

    @Test
    fun `the bar's words`() {
        assertEquals("3 selected", SelectWords.count(3))
        assertEquals("1,200 selected", SelectWords.count(1200))
        assertEquals("14 selected in 2 seasons", SelectWords.count(14, 2))
        assertEquals("8 selected", SelectWords.count(8, 1))
        assertEquals("Select all 236", SelectWords.selectAllOf(236))
        assertEquals("Select all of Season 2", SelectWords.selectAllOf("Season 2"))
        assertEquals("Select Example Movie, 2018", SelectWords.selectTitle("Example Movie", 2018))
    }
}
