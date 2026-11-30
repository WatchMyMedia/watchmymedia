package media.watchmy.client.model

import java.text.Normalizer

// Finding a setting by typing its name. Groups and the settings on their
// pages are searched by name, by the heading a setting sits under, and by a
// few other words people use for it. Nothing is ranked: what matches keeps
// the menu's order, so a setting is found where it lives.
//
// The same rules as the web app's and the Apple apps' searches, held to the
// cases all of them read (web/src/lib/settingsSearch.cases.json): a change
// here changes the cases and every app's search together.

/** A setting or a task on a group's page: [id] is where its page opens. */
data class SearchItem(val id: String, val name: String, val heading: String? = null, val words: List<String> = emptyList())

/** A group in the menu, with the settings on its page in the page's order. */
data class SearchGroup(val id: String, val name: String, val words: List<String> = emptyList(), val items: List<SearchItem> = emptyList())

/** [text] with the runs of it to mark: the typed words, where it holds them. */
data class Marked(val text: String, val marks: List<Mark>)

/** A run of a text, from [start] up to, not including, [end], in UTF-16 units, as Kotlin and JavaScript both count them. */
data class Mark(val start: Int, val end: Int)

data class ItemHit(
    val id: String,
    val name: Marked,
    /** When the name doesn't hold every typed word: the heading, or the other word, that does. */
    val line: Marked?,
)

data class GroupHit(
    val id: String,
    /** The group's own name or words hold every typed word; otherwise it is shown only for its settings. */
    val matched: Boolean,
    val name: Marked,
    val line: Marked?,
    val items: List<ItemHit>,
)

/** What to show while filtering, in the menu's order, and how many matched. */
data class SearchResult(val groups: List<GroupHit>, val count: Int) {
    val isEmpty: Boolean get() = count == 0
}

/** How short a typed word may be and still be found inside a word, not only at its start. */
const val ANYWHERE_FROM = 3

private val APOSTROPHES = setOf("'", "‘", "’", "ʼ")
private val MARKS = Regex("\\p{M}")

/** Folded text, with each folded character's place in the original: from [from] up to [to]. */
private class Folded(val text: String, val from: IntArray, val to: IntArray)

private fun Char.isLetterOrNumber(): Boolean = when (Character.getType(this).toByte()) {
    Character.UPPERCASE_LETTER, Character.LOWERCASE_LETTER, Character.TITLECASE_LETTER, Character.MODIFIER_LETTER, Character.OTHER_LETTER,
    Character.DECIMAL_DIGIT_NUMBER, Character.LETTER_NUMBER, Character.OTHER_NUMBER,
    -> true
    else -> false
}

/**
 * Letters and digits in lower case without accents; every other character is
 * a space, except apostrophes, which go, so "what’s" is "whats".
 */
private fun fold(s: String): Folded {
    val text = StringBuilder()
    val from = ArrayList<Int>()
    val to = ArrayList<Int>()
    var i = 0
    while (i < s.length) {
        val end = i + Character.charCount(s.codePointAt(i))
        val ch = s.substring(i, end)
        if (ch !in APOSTROPHES) {
            val base = MARKS.replace(Normalizer.normalize(ch, Normalizer.Form.NFD), "").lowercase()
            for (c in base) {
                text.append(if (c.isLetterOrNumber()) c else ' ')
                from += i
                to += end
            }
        }
        i = end
    }
    return Folded(text.toString(), from.toIntArray(), to.toIntArray())
}

/** The words typed, folded the same way. Empty when nothing searchable was typed. */
fun typedWords(typed: String): List<String> = fold(typed).text.split(' ').filter { it.isNotEmpty() }

/** Where a typed word is in folded text: at the start of a word, else anywhere once it is long enough; -1 when it isn't. */
private fun place(word: String, text: String): Int {
    var anywhere = -1
    var i = text.indexOf(word)
    while (i >= 0) {
        if (i == 0 || text[i - 1] == ' ') return i
        if (anywhere < 0) anywhere = i
        i = text.indexOf(word, i + 1)
    }
    return if (word.length >= ANYWHERE_FROM) anywhere else -1
}

private class Field(val raw: String) {
    val folded = fold(raw)
}

private fun Field?.has(word: String) = this != null && place(word, folded.text) >= 0

/** The text with each typed word it holds marked, joined where they touch. */
private fun marked(f: Field, words: List<String>): Marked {
    val spans = words.mapNotNull { w ->
        val at = place(w, f.folded.text)
        if (at < 0) null else Mark(f.folded.from[at], f.folded.to[at + w.length - 1])
    }.sortedBy { it.start }
    val marks = ArrayList<Mark>()
    for (s in spans) {
        val last = marks.lastOrNull()
        if (last != null && s.start <= last.end) marks[marks.lastIndex] = Mark(last.start, maxOf(last.end, s.end))
        else marks += s
    }
    return Marked(f.raw, marks)
}

/** The second line: shown only when the name leaves a word out; the heading if it holds one, else the first other word that does. */
private fun secondLine(name: Field, heading: Field?, others: List<Field>, words: List<String>): Marked? {
    val missing = words.filter { !name.has(it) }
    if (missing.isEmpty()) return null
    if (heading != null && missing.any { heading.has(it) }) return marked(heading, words)
    val other = others.firstOrNull { o -> missing.any { o.has(it) } }
    return other?.let { marked(it, words) }
}

/**
 * The groups and settings that hold every typed word, each in its name, its
 * heading or its other words, in the order given. A group is listed when it
 * matches itself or any of its settings do; the count is how many matched.
 */
fun searchGroups(groups: List<SearchGroup>, typed: String): SearchResult {
    val words = typedWords(typed)
    if (words.isEmpty()) return SearchResult(emptyList(), 0)
    var count = 0
    val hits = ArrayList<GroupHit>()
    for (g in groups) {
        val name = Field(g.name)
        val gWords = g.words.map(::Field)
        val matched = words.all { w -> name.has(w) || gWords.any { it.has(w) } }
        val items = g.items.mapNotNull { it ->
            val iName = Field(it.name)
            val heading = it.heading?.let(::Field)
            val others = it.words.map(::Field)
            if (!words.all { w -> iName.has(w) || heading.has(w) || others.any { o -> o.has(w) } }) null
            else ItemHit(it.id, marked(iName, words), secondLine(iName, heading, others, words))
        }
        if (!matched && items.isEmpty()) continue
        count += (if (matched) 1 else 0) + items.size
        hits += GroupHit(
            id = g.id,
            matched = matched,
            name = if (matched) marked(name, words) else Marked(g.name, emptyList()),
            line = if (matched) secondLine(name, null, gWords, words) else null,
            items = items,
        )
    }
    return SearchResult(hits, count)
}

/** A piece of a marked text, for drawing. */
data class MarkedPart(val text: String, val mark: Boolean)

/** The pieces of a marked text, in order, each with whether it is a typed word. */
fun Marked.parts(): List<MarkedPart> {
    val parts = ArrayList<MarkedPart>()
    var at = 0
    for (m in marks) {
        if (m.start > at) parts += MarkedPart(text.substring(at, m.start), false)
        parts += MarkedPart(text.substring(m.start, m.end), true)
        at = m.end
    }
    if (at < text.length) parts += MarkedPart(text.substring(at), false)
    return parts
}

/** "5 results", said above the matches. */
fun resultCount(n: Int): String = if (n == 1) "1 result" else "$n results"
