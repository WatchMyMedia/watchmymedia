package media.watchmy.client.ui

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * A character typed where a picture belongs (a ▶ for a remote's Right, ⌫
 * for a delete key, ★ before a rating, "Ch +" for a channel button) reads
 * differently on every TV and phone font, has no name for TalkBack and
 * doesn't match the app's own pictures. The screens draw those with
 * `WmmIcons` and the TV's key caps instead; this fails if one comes back in
 * a string or character in the phone's, tablet's or TV's code, or in the
 * words they share. Comments are left out, so code can still describe a key.
 *
 * What stays text: › in a path through Settings, · between facts, … at the
 * end of words, × in a picture's size, and • for a password's letters.
 */
class TypedCharactersTest {
    @Test
    fun `no visible words type a character in a picture's place`() {
        val found = sources().flatMap { file ->
            literals(file.readText()).filter { (_, text) -> TYPED.any { it in text } }.map { (line, text) -> "${file.relativeTo(android)}:$line \"$text\"" }
        }
        assertEquals("Typed characters where a picture belongs:\n" + found.joinToString("\n"), emptyList<String>(), found)
    }

    @Test
    fun `the check reads strings and characters, and leaves comments alone`() {
        val source = """
            // A ▶ key in a comment is fine.
            /* So is ★ here. */
            val a = "Play"
            val b = "Next ${'$'}{if (x) "▶" else ""}"
            val c = '⌫'
            val d = "Ch + 7"
        """.trimIndent()
        val texts = literals(source).map { it.second }
        assertTrue(texts.none { "★" in it })
        assertTrue(texts.any { "▶" in it })
        assertTrue(texts.any { "⌫" in it })
        assertTrue(texts.any { "Ch +" in it })
        assertTrue(sources().size > 100)
    }

    private val android: File = generateSequence(File("").absoluteFile) { it.parentFile }.first { File(it, "settings.gradle.kts").isFile && File(it, "mobile").isDirectory }

    private fun sources(): List<File> = listOf("mobile", "tv", "core/ui", "core/model", "core/presentation")
        .map { File(android, "$it/src/main/kotlin") }
        .flatMap { root -> root.walkTopDown().filter { it.isFile && it.extension == "kt" }.toList() }

    /** Each string and character literal in [source] with its line, comments skipped; a template's code is searched too. */
    private fun literals(source: String): List<Pair<Int, String>> {
        val out = mutableListOf<Pair<Int, String>>()
        var i = 0
        fun line(at: Int) = source.substring(0, at).count { it == '\n' } + 1
        while (i < source.length) {
            when {
                source.startsWith("//", i) -> i = source.indexOf('\n', i).let { if (it < 0) source.length else it }
                source.startsWith("/*", i) -> i = source.indexOf("*/", i + 2).let { if (it < 0) source.length else it + 2 }
                source.startsWith("\"\"\"", i) -> {
                    val end = source.indexOf("\"\"\"", i + 3).let { if (it < 0) source.length else it }
                    out += line(i) to source.substring(i + 3, end)
                    i = end + 3
                }
                source[i] == '"' -> {
                    val start = i
                    i++
                    var depth = 0
                    while (i < source.length && (depth > 0 || source[i] != '"')) {
                        when {
                            source[i] == '\\' -> i++
                            source.startsWith("\${", i) -> { depth++; i++ }
                            depth > 0 && source[i] == '{' -> depth++
                            depth > 0 && source[i] == '}' -> depth--
                            depth > 0 && source[i] == '"' -> {
                                // A string inside a template: skip to its end.
                                i++
                                while (i < source.length && source[i] != '"') i += if (source[i] == '\\') 2 else 1
                            }
                        }
                        i++
                    }
                    out += line(start) to source.substring(start + 1, i.coerceAtMost(source.length))
                    i++
                }
                source[i] == '\'' -> {
                    val end = if (source.getOrNull(i + 1) == '\\') source.indexOf('\'', i + 3) else i + 2
                    if (end in i + 2..i + 8 && source.getOrNull(end) == '\'') {
                        out += line(i) to source.substring(i + 1, end)
                        i = end + 1
                    } else {
                        i++
                    }
                }
                else -> i++
            }
        }
        return out
    }

    private companion object {
        /** Arrows, triangles, ticks, crosses, stars, dots and boxes typed for a picture, and channel buttons written as "Ch +". */
        val TYPED = listOf(
            "◀", "▶", "▲", "▼", "▾", "◂", "▸", "‹", "←", "→", "↑", "↓", "↗",
            "⌫", "⇧", "✕", "✖", "✓", "✔", "★", "☆", "●", "❚", "☐", "☑", "⋮", "⋯",
            "Ch +", "Ch −", "Ch+", "Ch−", "CH+", "CH−",
        )
    }
}
