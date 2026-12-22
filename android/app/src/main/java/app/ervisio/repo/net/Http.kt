package app.ervisio.repo.net

import java.io.ByteArrayOutputStream
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.net.URLEncoder
import java.security.MessageDigest
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.updateAndGet
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

class HttpResponse(val status: Int, val body: ByteArray, val location: String?) {
    val ok get() = status in 200..299
    fun text() = body.toString(Charsets.UTF_8)
}

/** Minimal HTTP client on [HttpURLConnection]. The token travels only to the origin it was given for. */
object Http {
    private const val MAX_BODY = 32 * 1024 * 1024
    private const val MAX_FILE = 200L * 1024 * 1024
    private const val MAX_REDIRECTS = 5

    suspend fun send(
        method: String,
        url: String,
        token: String? = null,
        body: ByteArray? = null,
        contentType: String = "application/json",
        accept: String = "application/json",
        /** Without it a redirect is returned as it is, and the body of a good answer is not read. */
        follow: Boolean = true,
    ): HttpResponse = exchange(method, url, token, body, contentType, accept, follow) { status, location, stream ->
        HttpResponse(status, stream?.let { read(it) } ?: ByteArray(0), location)
    }

    /** Writes a public file to [to] and returns its SHA-256. [onProgress] gets the bytes written so far, on the caller's thread. */
    suspend fun download(url: String, to: File, onProgress: (Long) -> Unit): String {
        val progress = MutableStateFlow(0L)
        return coroutineScope {
            val shown = launch { progress.collect { onProgress(it) } }
            val digest = MessageDigest.getInstance("SHA-256")
            exchange("GET", url, null, null, "", "*/*", true) { status, _, stream ->
                if (status != 200 || stream == null) throw IOException("HTTP $status")
                to.outputStream().use { out ->
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        ensureActive()
                        val n = stream.read(buffer)
                        if (n < 0) break
                        out.write(buffer, 0, n)
                        digest.update(buffer, 0, n)
                        if (progress.updateAndGet { it + n } > MAX_FILE) throw IOException("file too large")
                    }
                }
            }
            shown.cancel()
            digest.digest().joinToString("") { "%02x".format(it) }
        }
    }

    private suspend fun <T> exchange(
        method: String,
        url: String,
        token: String?,
        body: ByteArray?,
        contentType: String,
        accept: String,
        follow: Boolean,
        take: CoroutineScope.(status: Int, location: String?, body: InputStream?) -> T,
    ): T = withContext(Dispatchers.IO) {
        var target = url
        repeat(MAX_REDIRECTS + 1) {
            val connection = URL(target).openConnection() as HttpURLConnection
            try {
                connection.requestMethod = method
                connection.instanceFollowRedirects = false
                connection.connectTimeout = 15_000
                connection.readTimeout = 30_000
                connection.setRequestProperty("Accept", accept)
                if (token != null && sameOrigin(url, target)) connection.setRequestProperty("Authorization", "Bearer $token")
                if (body != null) {
                    connection.doOutput = true
                    connection.setRequestProperty("Content-Type", contentType)
                    connection.setFixedLengthStreamingMode(body.size)
                    connection.outputStream.use { it.write(body) }
                }
                val status = connection.responseCode
                val location = connection.getHeaderField("Location")?.let { URI(target).resolve(it).toString() }
                val redirect = status in setOf(301, 302, 303, 307, 308) && location != null
                // A moved repository answers 307/308: those keep the method and the body.
                if (follow && redirect && (method == "GET" || (status >= 307 && sameOrigin(url, location)))) {
                    if (target.startsWith("https:") && !location.startsWith("https:")) throw IOException("redirect to an insecure address")
                    target = location
                    return@repeat
                }
                val stream = if (status >= 400) connection.errorStream else if (follow) connection.inputStream else null
                return@withContext stream.use { take(status, location, it) }
            } finally {
                connection.disconnect()
            }
        }
        throw IOException("too many redirects")
    }

    fun form(vararg fields: Pair<String, String>): ByteArray =
        fields.joinToString("&") { (k, v) -> "${encode(k)}=${encode(v)}" }.toByteArray()

    /** Percent-encodes a path segment or a query value. */
    fun encode(value: String): String = URLEncoder.encode(value, "UTF-8").replace("+", "%20")

    fun sameOrigin(a: String, b: String): Boolean {
        val x = URI(a)
        val y = URI(b)
        return x.scheme.equals(y.scheme, true) && x.host.equals(y.host, true) && port(x) == port(y)
    }

    private fun port(uri: URI) = if (uri.port != -1) uri.port else if (uri.scheme.equals("https", true)) 443 else 80

    private fun read(input: InputStream): ByteArray {
        val out = ByteArrayOutputStream()
        val buffer = ByteArray(16 * 1024)
        while (true) {
            val n = input.read(buffer)
            if (n < 0) return out.toByteArray()
            out.write(buffer, 0, n)
            if (out.size() > MAX_BODY) throw IOException("response too large")
        }
    }
}
