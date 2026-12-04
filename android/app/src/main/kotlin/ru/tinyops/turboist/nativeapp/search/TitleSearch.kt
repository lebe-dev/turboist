package ru.tinyops.turboist.nativeapp.search

/**
 * Whether a title carries what was typed, ignoring case and punctuation.
 *
 * A name written "V-Board" is remembered as those words together, so someone
 * typing "vboard" means it. Comparing the folded forms means the hyphen, the
 * spacing and the capital letters are not things the user has to reproduce.
 */
fun String.matchesSearchQuery(query: String): Boolean {
    val needle = query.searchFold()
    return needle.isEmpty() || searchFold().contains(needle)
}

/** The letters and digits of the text, folded to lower case; everything else is a separator. */
fun String.searchFold(): String =
    buildString(length) {
        for (character in this@searchFold) {
            if (character.isLetterOrDigit()) append(character.lowercaseChar())
        }
    }
