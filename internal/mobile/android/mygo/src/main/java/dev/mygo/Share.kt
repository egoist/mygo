package dev.mygo

/**
 * Runs a share's work and answers Go's Share call once: with an empty error once the sheet showed, or with what
 * failed, as FileProvider throws for a file outside the provider's roots. Go waits for that answer.
 */
internal fun <T> answerShare(req: Long, send: (Long, String) -> Unit, block: () -> T): T? {
    return try {
        val result = block()
        send(req, "")
        result
    } catch (e: Exception) {
        send(req, e.toString())
        null
    }
}
