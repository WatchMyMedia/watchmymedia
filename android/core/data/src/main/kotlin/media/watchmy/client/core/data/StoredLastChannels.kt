package media.watchmy.client.core.data

import media.watchmy.client.model.LastChannels

/**
 * Each server's Last channel for a person, in the device's settings
 * ([Stored.lastChannels]): the last [MAX] kept, so the list can't grow
 * without end. A server removed from the device leaves its entry behind, unread.
 */
internal class StoredLastChannels(private val store: LocalStore) : LastChannels {
    override fun recalled(key: String): String? = store.value.lastChannels[key]

    override fun keep(key: String, channelId: String?) {
        if (store.value.lastChannels[key] == channelId) return
        store.update { s ->
            val kept = LinkedHashMap(s.lastChannels)
            kept.remove(key)
            if (channelId != null) kept[key] = channelId
            while (kept.size > MAX) kept.remove(kept.keys.first())
            s.copy(lastChannels = kept)
        }
    }

    private companion object {
        const val MAX = 50
    }
}
