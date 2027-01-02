package dev.mygo

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class FallbackScriptsTest {
    @Test fun wrapUserScriptHonorsFlags() {
        assertEquals("if(window===window.top){boot()}", wrapUserScript("boot()", ""))
        assertEquals("boot()", wrapUserScript("boot()", "a"))
        val endMain = wrapUserScript("boot()", "e")
        assertTrue(endMain.startsWith("if(window===window.top){"))
        assertTrue(endMain.contains("DOMContentLoaded"))
        assertTrue(endMain.contains("boot()"))
        val endAll = wrapUserScript("boot()", "ea")
        assertFalse(endAll.startsWith("if(window===window.top){"))
        assertTrue(endAll.contains("DOMContentLoaded"))
    }

    @Test fun fallbackInitBundleGuardsOnceAndScopesBodyScript() {
        assertEquals("", fallbackInitBundle(emptyList(), includeBodyScript = false))

        val external = fallbackInitBundle(listOf("if(window===window.top){a()}"), includeBodyScript = false)
        assertTrue(external.contains("Symbol.for('mygo.android.init')"))
        assertTrue(external.contains("if(window===window.top){a()}"))
        assertFalse(external.contains("__mygoBodies"))

        val appPage = fallbackInitBundle(listOf("if(window===window.top){a()}"), includeBodyScript = true)
        assertTrue(appPage.contains("Symbol.for('mygo.android.init')"))
        assertTrue(appPage.contains("__mygoBodies"))
        assertTrue(appPage.indexOf("__mygoBodies") < appPage.indexOf("if(window===window.top){a()}"))

        val bodyOnly = fallbackInitBundle(emptyList(), includeBodyScript = true)
        assertTrue(bodyOnly.contains("__mygoBodies"))
    }

    @Test fun injectScriptTagFindsEarliestSafeSpot() {
        val src = "/__mygo_init_test.js"
        val tag = """<script src="$src"></script>"""

        assertEquals(
            "<!doctype html><html><head>$tag<title>x</title></head><body>hi</body></html>",
            injectScriptTag("<!doctype html><html><head><title>x</title></head><body>hi</body></html>", src),
        )
        assertEquals(
            """<html><HEAD data-x="1">$tag<script>go()</script></HEAD></html>""",
            injectScriptTag("""<html><HEAD data-x="1"><script>go()</script></HEAD></html>""", src),
        )
        assertEquals(
            "<html lang=\"en\">$tag<body><header>top</header></body></html>",
            injectScriptTag("<html lang=\"en\"><body><header>top</header></body></html>", src),
        )
        assertEquals(
            "<!DOCTYPE html>$tag<script>console.log(typeof window.mygo)</script>",
            injectScriptTag("<!DOCTYPE html><script>console.log(typeof window.mygo)</script>", src),
        )
        assertEquals(
            "$tag<header>not head</header><script>go()</script>",
            injectScriptTag("<header>not head</header><script>go()</script>", src),
        )
        assertEquals(
            "\uFEFF$tag<script>go()</script>",
            injectScriptTag("\uFEFF<script>go()</script>", src),
        )
    }

    @Test fun injectScriptTagPreservesUtf8BytesAndBom() {
        val src = "/__mygo_init_test.js"
        val tag = """<script src="$src"></script>"""

        val utf8 = "<!doctype html><html><head><title>你好</title></head><body>🎉</body></html>"
        val got = String(injectScriptTag(utf8.toByteArray(Charsets.UTF_8), src), Charsets.UTF_8)
        assertEquals("<!doctype html><html><head>$tag<title>你好</title></head><body>🎉</body></html>", got)

        val bom = byteArrayOf(0xEF.toByte(), 0xBB.toByte(), 0xBF.toByte())
        val bare = bom + "<script>x()</script>".toByteArray(Charsets.UTF_8)
        val want = bom + (tag + "<script>x()</script>").toByteArray(Charsets.UTF_8)
        assertArrayEquals(want, injectScriptTag(bare, src))
    }

    @Test fun canInjectHtmlResponseFiltersSafely() {
        assertTrue(canInjectHtmlResponse("GET", true, 200, "text/html", "utf-8", emptyMap()))
        assertTrue(canInjectHtmlResponse("GET", true, 200, "TEXT/HTML", null, mapOf("Content-Encoding" to "identity")))
        assertTrue(canInjectHtmlResponse("POST", true, 200, "text/html", "iso-8859-1", null))

        // Subframes and fetch() calls must not have HTML rewritten.
        assertFalse(canInjectHtmlResponse("GET", false, 200, "text/html", "utf-8", emptyMap()))
        // Non-200 or non-GET/POST responses must not be rewritten.
        assertFalse(canInjectHtmlResponse("GET", true, 304, "text/html", "utf-8", emptyMap()))
        assertFalse(canInjectHtmlResponse("GET", true, 206, "text/html", "utf-8", emptyMap()))
        assertFalse(canInjectHtmlResponse("GET", true, 404, "text/html", "utf-8", emptyMap()))
        assertFalse(canInjectHtmlResponse("HEAD", true, 200, "text/html", "utf-8", emptyMap()))
        // Non-HTML, compressed, or non-ASCII-superset responses must not be rewritten.
        assertFalse(canInjectHtmlResponse("GET", true, 200, "application/javascript", "utf-8", emptyMap()))
        assertFalse(canInjectHtmlResponse("GET", true, 200, "text/html", "utf-8", mapOf("content-encoding" to "gzip")))
        assertFalse(canInjectHtmlResponse("GET", true, 200, "text/html", "utf-16", emptyMap()))
    }

    @Test fun injectedHtmlHeadersDropsEtagAndUpdatesContentLength() {
        val headers = injectedHtmlHeaders(
            mapOf(
                "Content-Type" to "text/html; charset=utf-8",
                "content-length" to "42",
                "ETag" to "\"abc\"",
                "Cache-Control" to "no-cache",
            ),
            contentLength = 128,
        )
        assertEquals("text/html; charset=utf-8", headers["Content-Type"])
        assertEquals("no-cache", headers["Cache-Control"])
        assertEquals("128", headers["Content-Length"])
        assertFalse(headers.keys.any { it.equals("ETag", ignoreCase = true) })
        assertEquals(1, headers.keys.count { it.equals("Content-Length", ignoreCase = true) })
    }
}
