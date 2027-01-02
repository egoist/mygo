package dev.mygo

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class ShareTest {
    @Test fun successIsAnsweredOnce() {
        val answers = mutableListOf<Pair<Long, String>>()
        val result = answerShare(7, { req, error -> answers += req to error }) { "shown" }
        assertEquals("shown", result)
        assertEquals(listOf(7L to ""), answers)
    }

    @Test fun failureIsAnsweredAsAnError() {
        val answers = mutableListOf<Pair<Long, String>>()
        val result = answerShare<Unit>(9, { req, error -> answers += req to error }) {
            throw IllegalArgumentException(
                "Failed to find configured root that contains /data/user/0/dev.mygo.example/databases/app.log"
            )
        }
        assertNull(result)
        assertEquals(1, answers.size)
        assertEquals(9L, answers[0].first)
        assertTrue(answers[0].second.contains("Failed to find configured root"))
    }
}
