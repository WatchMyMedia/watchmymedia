package media.watchmy.client.model

/**
 * The channel watched before the one on now, for Last channel, kept on the
 * device for each server and person ([lastChannelKey]), so it is there after
 * leaving Live TV and coming back.
 */
interface LastChannels {
    /** The channel id kept for [key]; null when none was. */
    fun recalled(key: String): String?

    /** Keeps [channelId] for [key], or forgets it with null. */
    fun keep(key: String, channelId: String?)

    /** Nowhere to keep it beyond the screen: tests that don't ask. */
    object None : LastChannels {
        override fun recalled(key: String): String? = null
        override fun keep(key: String, channelId: String?) = Unit
    }

    /** Kept in memory: the fakes'. */
    class InMemory : LastChannels {
        private val kept = java.util.concurrent.ConcurrentHashMap<String, String>()
        override fun recalled(key: String): String? = kept[key]
        override fun keep(key: String, channelId: String?) {
            if (channelId == null) kept.remove(key) else kept[key] = channelId
        }
    }
}

/** Whose Last channel it is: one server's, for one person. */
fun lastChannelKey(serverId: String?, userId: Long?): String? =
    if (serverId == null || userId == null) null else "$serverId/$userId"
