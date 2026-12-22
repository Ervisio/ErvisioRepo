package app.ervisio.repo.data

import android.util.AtomicFile
import androidx.compose.runtime.mutableStateSetOf
import java.io.File
import java.security.MessageDigest
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable

/** What is being edited: [path] on the branch [ref], or with [create] a new file started in the folder [path]. */
@Serializable
data class DraftKey(val server: String, val repo: RepoRef, val ref: String, val path: String, val create: Boolean = false)

/** The edited text. [oid] is the version it started from, empty for a file to create. */
@Serializable
data class Draft(val path: String = "", val oid: String = "", val text: String = "", val crlf: Boolean = false)

@Serializable
private data class Saved(val key: DraftKey, val draft: Draft)

/** Edits not committed yet, kept in the app's private folder: Android may close the app at any time. */
class Drafts(private val dir: File, private val scope: CoroutineScope) {
    // One thread, so that a load sees the save asked just before it.
    private val disk = Dispatchers.IO.limitedParallelism(1)

    /** Every draft on the phone. */
    val keys = mutableStateSetOf<DraftKey>()

    init {
        scope.launch {
            keys += withContext(disk) { dir.list().orEmpty().mapNotNull { read(AtomicFile(File(dir, it)))?.key } }
        }
    }

    suspend fun load(key: DraftKey): Draft? = withContext(disk) { read(file(key))?.draft }

    fun save(key: DraftKey, draft: Draft) {
        keys += key
        scope.launch(disk) {
            dir.mkdirs()
            val file = file(key)
            val out = runCatching { file.startWrite() }.getOrNull() ?: return@launch
            runCatching { out.write(AppJson.encodeToString(Saved.serializer(), Saved(key, draft)).toByteArray()) }
                .onSuccess { file.finishWrite(out) }
                .onFailure { file.failWrite(out) }
        }
    }

    fun remove(key: DraftKey) {
        keys -= key
        scope.launch(disk) { file(key).delete() }
    }

    fun clear() {
        keys.clear()
        scope.launch(disk) { dir.deleteRecursively() }
    }

    private fun read(file: AtomicFile) = runCatching { AppJson.decodeFromString<Saved>(file.readFully().toString(Charsets.UTF_8)) }.getOrNull()

    private fun file(key: DraftKey): AtomicFile {
        val name = MessageDigest.getInstance("SHA-256").digest(AppJson.encodeToString(DraftKey.serializer(), key).toByteArray())
        return AtomicFile(File(dir, name.joinToString("") { "%02x".format(it) }))
    }
}
