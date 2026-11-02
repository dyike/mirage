package com.dyike.mirage;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.ContentProvider;
import android.content.ContentValues;
import android.content.Context;
import android.app.KeyguardManager;
import android.app.Activity;
import android.app.Application;
import android.os.Bundle;
import android.database.Cursor;
import android.database.MatrixCursor;
import android.net.Uri;
import android.os.ParcelFileDescriptor;
import android.provider.OpenableColumns;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileNotFoundException;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.Comparator;

/** A private, read-only provider. Android grants receivers access to the
 * specific image URI carried by ClipData; no storage permission is needed. */
public final class ClipboardProvider extends ContentProvider {
    private static final int LIMIT = 32 * 1024 * 1024;
    static volatile Activity foregroundActivity;

    private static boolean focused() {
        Activity activity = foregroundActivity;
        return activity != null && activity.hasWindowFocus();
    }

    public static byte[] read(Context context) throws Exception {
        // An unfocused getPrimaryClip() also returns null; distinguish that
        // from a genuinely empty clipboard so remote data cannot erase it.
        if (!focused()) throw new IllegalStateException("clipboard requires window focus");
        KeyguardManager keyguard = (KeyguardManager) context.getSystemService(Context.KEYGUARD_SERVICE);
        if (keyguard != null && keyguard.isKeyguardLocked()) return null;
        ClipboardManager manager = (ClipboardManager) context.getSystemService(Context.CLIPBOARD_SERVICE);
        ClipData clip = manager.getPrimaryClip();
        if (clip == null || clip.getItemCount() == 0) return new byte[]{0};
        ClipData.Item item = clip.getItemAt(0);
        Uri uri = item.getUri();
        if (uri != null && "content".equals(uri.getScheme())) {
            String mime = context.getContentResolver().getType(uri);
            if (mime != null && mime.startsWith("image/")) {
                try (InputStream input = context.getContentResolver().openInputStream(uri)) {
                    if (input == null) return null;
                    ByteArrayOutputStream output = new ByteArrayOutputStream();
                    output.write(2);
                    byte[] block = new byte[32768];
                    int count;
                    while ((count = input.read(block)) >= 0) {
                        if (output.size() + count > LIMIT + 1) throw new IllegalArgumentException("clipboard image is too large");
                        output.write(block, 0, count);
                    }
                    return output.toByteArray();
                }
            }
        }
        CharSequence text = item.getText();
        if (text == null) return null;
        byte[] bytes = text.toString().getBytes(StandardCharsets.UTF_8);
        if (bytes.length > 1024 * 1024) throw new IllegalArgumentException("clipboard text is too large");
        byte[] result = new byte[bytes.length + 1];
        result[0] = 1;
        System.arraycopy(bytes, 0, result, 1, bytes.length);
        return result;
    }

    public static void write(Context context, int kind, byte[] bytes) throws Exception {
        if (!focused()) throw new IllegalStateException("clipboard requires window focus");
        if (bytes.length > LIMIT) throw new IllegalArgumentException("clipboard is too large");
        ClipboardManager manager = (ClipboardManager) context.getSystemService(Context.CLIPBOARD_SERVICE);
        if (kind == 1) {
            manager.setPrimaryClip(ClipData.newPlainText("Mirage", new String(bytes, StandardCharsets.UTF_8)));
            return;
        }
        File directory = new File(context.getCacheDir(), "clipboard");
        if (!directory.isDirectory() && !directory.mkdirs()) throw new FileNotFoundException("clipboard cache unavailable");
        StringBuilder name = new StringBuilder();
        for (byte b : MessageDigest.getInstance("SHA-256").digest(bytes)) name.append(String.format("%02x", b & 255));
        File image = new File(directory, name + ".png");
        if (!image.exists()) {
            File pending = File.createTempFile("pending-", ".png", directory);
            try {
                try (FileOutputStream output = new FileOutputStream(pending)) { output.write(bytes); }
                if (!pending.renameTo(image)) throw new FileNotFoundException("clipboard cache write failed");
            } finally { pending.delete(); }
        }
        image.setLastModified(System.currentTimeMillis());
        Uri uri = new Uri.Builder().scheme("content").authority(context.getPackageName() + ".clipboard").appendPath(image.getName()).build();
        manager.setPrimaryClip(ClipData.newUri(context.getContentResolver(), "Mirage image", uri));
        // Keep recent copies alive for paste targets that open the URI later.
        File[] files = directory.listFiles();
        if (files != null && files.length > 16) {
            Arrays.sort(files, new Comparator<File>() {
                @Override public int compare(File a, File b) { return Long.compare(b.lastModified(), a.lastModified()); }
            });
            for (int i = 16; i < files.length; i++) if (!files[i].equals(image)) files[i].delete();
        }
    }

    private File image(Uri uri) throws FileNotFoundException {
        String name = uri.getLastPathSegment();
        if (uri.getPathSegments().size() != 1 || name == null || !name.matches("[0-9a-f]{64}\\.png")) throw new FileNotFoundException();
        File file = new File(new File(getContext().getCacheDir(), "clipboard"), name);
        if (!file.isFile()) throw new FileNotFoundException();
        return file;
    }

    @Override public boolean onCreate() {
        // Providers start before the first Activity, including cold starts.
        ((Application) getContext().getApplicationContext()).registerActivityLifecycleCallbacks(new Application.ActivityLifecycleCallbacks() {
            @Override public void onActivityResumed(Activity activity) { foregroundActivity = activity; }
            @Override public void onActivityPaused(Activity activity) { if (foregroundActivity == activity) foregroundActivity = null; }
            @Override public void onActivityDestroyed(Activity activity) { NativeFields.destroyed(activity); if (foregroundActivity == activity) foregroundActivity = null; }
            @Override public void onActivityCreated(Activity activity, Bundle state) {}
            @Override public void onActivityStarted(Activity activity) {}
            @Override public void onActivityStopped(Activity activity) {}
            @Override public void onActivitySaveInstanceState(Activity activity, Bundle state) {}
        });
        return true;
    }
    @Override public String getType(Uri uri) { return "image/png"; }
    @Override public ParcelFileDescriptor openFile(Uri uri, String mode) throws FileNotFoundException {
        if (!"r".equals(mode)) throw new FileNotFoundException("read only");
        return ParcelFileDescriptor.open(image(uri), ParcelFileDescriptor.MODE_READ_ONLY);
    }
    @Override public Cursor query(Uri uri, String[] projection, String selection, String[] args, String order) {
        try {
            File file = image(uri);
            if (projection == null) projection = new String[]{OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE};
            MatrixCursor cursor = new MatrixCursor(projection, 1);
            Object[] row = new Object[projection.length];
            for (int i = 0; i < projection.length; i++) {
                if (OpenableColumns.DISPLAY_NAME.equals(projection[i])) row[i] = file.getName();
                if (OpenableColumns.SIZE.equals(projection[i])) row[i] = file.length();
            }
            cursor.addRow(row);
            return cursor;
        } catch (FileNotFoundException missing) { return null; }
    }
    @Override public Uri insert(Uri uri, ContentValues values) { throw new UnsupportedOperationException(); }
    @Override public int update(Uri uri, ContentValues values, String selection, String[] args) { throw new UnsupportedOperationException(); }
    @Override public int delete(Uri uri, String selection, String[] args) { throw new UnsupportedOperationException(); }
}
