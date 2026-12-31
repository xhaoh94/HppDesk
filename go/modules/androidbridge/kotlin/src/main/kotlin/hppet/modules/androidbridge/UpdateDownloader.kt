// SPDX-License-Identifier: AGPL-3.0-only

package hppet.modules.androidbridge

import android.app.DownloadManager
import android.content.Context
import android.net.Uri
import android.os.ParcelFileDescriptor
import dev.mygo.Native
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import java.io.InputStream
import java.security.MessageDigest
import java.util.concurrent.Executors

/**
 * 使用系统 DownloadManager 下载更新包，并定期把进度/结果反馈给 Go 界面。
 *
 * 下载完成后先通过 openDownloadedFile 复制到应用私有 filesDir/updates 并校验
 * SHA-256，再交给 FileProvider 打开系统安装器。外部下载目录中的文件随后由
 * DownloadManager 清理，安装使用私有副本，不会被系统清理器或外部存储挂载变化删掉。
 */
internal object UpdateDownloader {
    private const val PREFS = "hppet_update_download"
    private const val KEY_ID = "id"
    private const val KEY_VERSION = "version"
    private const val KEY_SHA256 = "sha256"
    private const val KEY_STATE = "state"
    private const val KEY_PATH = "path"
    private const val KEY_ERROR = "error"

    private const val STATE_NONE = "none"
    private const val STATE_DOWNLOADING = "downloading"
    private const val STATE_VERIFYING = "verifying"
    private const val STATE_READY = "ready"
    private const val STATE_FAILED = "failed"

    private val lock = Any()
    private val io = Executors.newSingleThreadExecutor { runnable ->
        Thread(runnable, "hppet-update").apply { isDaemon = true }
    }

    private var loaded = false
    private var id = 0L
    private var version = ""
    private var sha256 = ""
    private var state = STATE_NONE
    private var path = ""
    private var error = ""
    private var verifying = false

    fun download(url: String, sha256Hex: String, versionName: String): String {
        val ctx = Native.context
        val manager = manager(ctx)
        val version = versionName.trim().ifEmpty { "update" }
        val name = fileName(version)
        synchronized(lock) {
            ensureLoadedLocked(ctx)
            cancelLocked(ctx, manager)
            updatesDir(ctx).listFiles()?.forEach { runCatching { it.delete() } }
            val externalDir = ctx.getExternalFilesDir(null) ?: ctx.filesDir
            runCatching { File(externalDir, name).delete() }
            val request = DownloadManager.Request(Uri.parse(url))
                .setTitle("HPPDesk $version")
                .setDescription("正在下载更新包")
                .setMimeType("application/vnd.android.package-archive")
                .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE)
                .setDestinationInExternalFilesDir(ctx, null, name)
                .setAllowedOverMetered(true)
            val newId = try {
                manager.enqueue(request)
            } catch (t: Throwable) {
                return JSONObject()
                    .put("ok", false)
                    .put("error", t.message ?: "启动系统下载失败")
                    .toString()
            }
            id = newId
            this.version = version
            this.sha256 = sha256Hex.trim().lowercase()
            state = STATE_DOWNLOADING
            path = ""
            error = ""
            verifying = false
            persistLocked(ctx)
            return JSONObject()
                .put("ok", true)
                .put("id", newId)
                .put("version", version)
                .toString()
        }
    }

    fun status(): String {
        val ctx = Native.context
        val manager = manager(ctx)
        synchronized(lock) {
            ensureLoadedLocked(ctx)
            if (state == STATE_NONE) {
                return snapshotLocked(0, 0, 0)
            }
            if (state == STATE_READY) {
                val file = File(path)
                if (!file.isFile) {
                    clearLocked(ctx)
                    return snapshotLocked(0, 0, 0)
                }
                return snapshotLocked(100, file.length(), file.length())
            }
            if (state == STATE_FAILED) {
                return snapshotLocked(0, 0, 0)
            }
            if (verifying || state == STATE_VERIFYING) {
                return snapshotLocked(100, 0, 0)
            }
            if (id == 0L) {
                failLocked(ctx, manager, "系统下载任务已丢失，请重新下载")
                return snapshotLocked(0, 0, 0)
            }

            var downloadStatus = -1
            var downloaded = 0L
            var total = 0L
            var reason = 0
            manager.query(DownloadManager.Query().setFilterById(id))?.use { cursor ->
                if (cursor.moveToFirst()) {
                    downloadStatus = cursor.getInt(cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS))
                    downloaded = cursor.getLong(cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_BYTES_DOWNLOADED_SO_FAR))
                    total = cursor.getLong(cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_TOTAL_SIZE_BYTES))
                    reason = cursor.getInt(cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_REASON))
                }
            }
            return when (downloadStatus) {
                DownloadManager.STATUS_SUCCESSFUL -> {
                    state = STATE_VERIFYING
                    error = ""
                    persistLocked(ctx)
                    if (!verifying) {
                        verifying = true
                        val downloadId = id
                        val downloadVersion = version
                        val downloadSha = sha256
                        io.execute { finalize(ctx, manager, downloadId, downloadVersion, downloadSha) }
                    }
                    snapshotLocked(100, maxOf(downloaded, total), maxOf(downloaded, total))
                }
                DownloadManager.STATUS_FAILED -> {
                    failLocked(ctx, manager, describeFailure(reason))
                    snapshotLocked(0, downloaded, total)
                }
                DownloadManager.STATUS_PENDING,
                DownloadManager.STATUS_PAUSED,
                DownloadManager.STATUS_RUNNING -> {
                    state = STATE_DOWNLOADING
                    val percent = if (total > 0) {
                        ((downloaded * 100) / total).toInt().coerceIn(0, 100)
                    } else {
                        -1
                    }
                    snapshotLocked(percent, downloaded, total)
                }
                else -> {
                    val fallback = File(ctx.getExternalFilesDir(null) ?: ctx.filesDir, fileName(version))
                    if (fallback.isFile && fallback.length() > 0) {
                        state = STATE_VERIFYING
                        persistLocked(ctx)
                        if (!verifying) {
                            verifying = true
                            val downloadId = id
                            val downloadVersion = version
                            val downloadSha = sha256
                            io.execute { finalize(ctx, manager, downloadId, downloadVersion, downloadSha) }
                        }
                        snapshotLocked(100, fallback.length(), fallback.length())
                    } else {
                        failLocked(ctx, manager, "系统下载任务已丢失，请重新下载")
                        snapshotLocked(0, 0, 0)
                    }
                }
            }
        }
    }

    private fun finalize(
        ctx: Context,
        manager: DownloadManager,
        downloadId: Long,
        downloadVersion: String,
        downloadSha: String,
    ) {
        val dir = updatesDir(ctx)
        val finalFile = File(dir, fileName(downloadVersion))
        val temp = File(dir, "${finalFile.name}.part")
        try {
            if (!dir.isDirectory && !dir.mkdirs()) {
                throw IOException("无法创建更新目录")
            }
            runCatching { temp.delete() }
            val digest = MessageDigest.getInstance("SHA-256")
            val input: InputStream = try {
                ParcelFileDescriptor.AutoCloseInputStream(manager.openDownloadedFile(downloadId))
            } catch (_: Throwable) {
                val fallback = File(ctx.getExternalFilesDir(null) ?: ctx.filesDir, fileName(downloadVersion))
                if (!fallback.isFile) {
                    throw IOException("更新包文件不存在，请重新下载")
                }
                fallback.inputStream()
            }
            input.use { source ->
                FileOutputStream(temp).use { output ->
                    val buffer = ByteArray(64 * 1024)
                    while (true) {
                        val read = source.read(buffer)
                        if (read <= 0) break
                        output.write(buffer, 0, read)
                        digest.update(buffer, 0, read)
                    }
                    output.flush()
                    runCatching { output.fd.sync() }
                }
            }
            val actual = digest.digest().joinToString("") { "%02x".format(it) }
            if (downloadSha.isNotEmpty() && !actual.equals(downloadSha, ignoreCase = true)) {
                throw IOException("更新包校验失败，请重新下载")
            }
            if (finalFile.exists()) {
                finalFile.delete()
            }
            if (!temp.renameTo(finalFile)) {
                temp.copyTo(finalFile, overwrite = true)
                temp.delete()
            }
            runCatching { manager.remove(downloadId) }
            synchronized(lock) {
                if (id == downloadId) {
                    id = 0L
                    state = STATE_READY
                    path = finalFile.absolutePath
                    error = ""
                    verifying = false
                    persistLocked(ctx)
                } else {
                    runCatching { finalFile.delete() }
                }
            }
        } catch (t: Throwable) {
            runCatching { temp.delete() }
            runCatching { manager.remove(downloadId) }
            synchronized(lock) {
                if (id == downloadId) {
                    id = 0L
                    state = STATE_FAILED
                    path = ""
                    error = t.message?.takeIf { it.isNotBlank() } ?: "更新包校验失败，请重新下载"
                    verifying = false
                    persistLocked(ctx)
                }
            }
        }
    }

    private fun ensureLoadedLocked(ctx: Context) {
        if (loaded) return
        loaded = true
        val prefs = prefs(ctx)
        id = prefs.getLong(KEY_ID, 0L)
        version = prefs.getString(KEY_VERSION, "") ?: ""
        sha256 = prefs.getString(KEY_SHA256, "") ?: ""
        state = prefs.getString(KEY_STATE, STATE_NONE) ?: STATE_NONE
        path = prefs.getString(KEY_PATH, "") ?: ""
        error = prefs.getString(KEY_ERROR, "") ?: ""
        verifying = false

        val installed = runCatching {
            ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName.orEmpty()
        }.getOrDefault("")
        if (state == STATE_READY) {
            val file = File(path)
            if (!file.isFile || version == installed) {
                runCatching { file.delete() }
                clearLocked(ctx)
            }
        } else if (state == STATE_VERIFYING) {
            state = STATE_DOWNLOADING
        } else if (state == STATE_FAILED && version == installed) {
            clearLocked(ctx)
        } else if (state != STATE_FAILED && state != STATE_DOWNLOADING && id == 0L) {
            clearLocked(ctx)
        }
        if (state == STATE_DOWNLOADING && id == 0L) {
            clearLocked(ctx)
        }
    }

    private fun cancelLocked(ctx: Context, manager: DownloadManager) {
        if (id != 0L) {
            runCatching { manager.remove(id) }
        }
        id = 0L
        version = ""
        sha256 = ""
        state = STATE_NONE
        path = ""
        error = ""
        verifying = false
        prefs(ctx).edit().clear().apply()
    }

    private fun clearLocked(ctx: Context) {
        id = 0L
        version = ""
        sha256 = ""
        state = STATE_NONE
        path = ""
        error = ""
        verifying = false
        prefs(ctx).edit().clear().apply()
    }

    private fun failLocked(ctx: Context, manager: DownloadManager, message: String) {
        if (id != 0L) {
            runCatching { manager.remove(id) }
        }
        id = 0L
        state = STATE_FAILED
        path = ""
        error = message
        verifying = false
        persistLocked(ctx)
    }

    private fun persistLocked(ctx: Context) {
        prefs(ctx).edit()
            .putLong(KEY_ID, id)
            .putString(KEY_VERSION, version)
            .putString(KEY_SHA256, sha256)
            .putString(KEY_STATE, state)
            .putString(KEY_PATH, path)
            .putString(KEY_ERROR, error)
            .apply()
    }

    private fun snapshotLocked(progress: Int, downloaded: Long, total: Long): String =
        JSONObject()
            .put("ok", true)
            .put("state", state)
            .put("progress", progress)
            .put("downloaded", downloaded)
            .put("total", total)
            .put("version", version)
            .put("path", path)
            .put("error", error)
            .toString()

    private fun describeFailure(reason: Int): String = when (reason) {
        DownloadManager.ERROR_INSUFFICIENT_SPACE -> "存储空间不足，无法下载更新包"
        DownloadManager.ERROR_DEVICE_NOT_FOUND -> "未找到存储设备，无法下载更新包"
        DownloadManager.ERROR_FILE_ALREADY_EXISTS -> "更新包已存在，请重新下载"
        DownloadManager.ERROR_HTTP_DATA_ERROR,
        DownloadManager.ERROR_UNHANDLED_HTTP_CODE,
        DownloadManager.ERROR_CANNOT_RESUME,
        DownloadManager.ERROR_TOO_MANY_REDIRECTS -> "下载失败，请检查网络后重试"
        DownloadManager.ERROR_UNKNOWN -> "系统下载失败，请稍后重试"
        else -> "系统下载失败（原因码 $reason）"
    }

    private fun manager(ctx: Context): DownloadManager =
        ctx.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager

    private fun prefs(ctx: Context) =
        ctx.getSharedPreferences(PREFS, Context.MODE_PRIVATE)

    private fun updatesDir(ctx: Context): File =
        File(ctx.filesDir, "updates").apply { if (!exists()) mkdirs() }

    private fun fileName(version: String): String {
        val safe = version.trim().replace(Regex("[^A-Za-z0-9._-]"), "_").ifEmpty { "update" }
        return "hppet-$safe.apk"
    }
}
