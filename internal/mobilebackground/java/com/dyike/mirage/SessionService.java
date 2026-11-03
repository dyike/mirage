package com.dyike.mirage;

import android.app.Activity;
import android.app.Application;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.ContentProvider;
import android.content.ContentValues;
import android.database.Cursor;
import android.net.Uri;
import android.view.WindowManager;
import java.util.Collections;
import java.util.Set;
import java.util.WeakHashMap;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.IBinder;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.os.VibrationEffect;
import android.os.Vibrator;
import android.provider.Settings;

/** Holds a user-started remote connection for at most two background minutes. */
public final class SessionService extends Service {
    private static final long GRACE_MS = 120000;
    private static final Handler MAIN = new Handler(Looper.getMainLooper());
    private static volatile boolean active, background, expired;
    private static boolean registered;
    private static final Set<Activity> resumed = Collections.newSetFromMap(new WeakHashMap<Activity, Boolean>());
    private static int started;
    private static long backgroundAt;
    private static Context application;
    private static SessionService running;
    private static PowerManager.WakeLock wake;
    private static final Runnable EXPIRY = new Runnable() {
        @Override public void run() {
            if (!active || !background) return;
            expired = true;
            releaseWake();
            if (running != null) running.stopSelf();
        }
    };

    // Registered by a private provider before the first Activity starts. Waiting
    // until the first connection would miss the already-resumed Activity.
    private static void initialize(Context context) {
        application = context.getApplicationContext();
        if (!registered) {
            ((Application) application).registerActivityLifecycleCallbacks(new Application.ActivityLifecycleCallbacks() {
                @Override public void onActivityStarted(Activity a) {
                    started++;
                    background = false;
                    MAIN.removeCallbacks(EXPIRY);
                    releaseWake();
                }
                @Override public void onActivityStopped(Activity a) {
                    started = Math.max(0, started - 1);
                    if (started != 0 || a.isChangingConfigurations()) return;
                    background = true;
                    backgroundAt = SystemClock.elapsedRealtime();
                    scheduleExpiry();
                }
                @Override public void onActivityResumed(Activity a) {
                    resumed.add(a);
                    updateScreen(a, active);
                    background = false;
                    MAIN.removeCallbacks(EXPIRY);
                    releaseWake();
                }
                @Override public void onActivityCreated(Activity a, Bundle b) {}
                @Override public void onActivityPaused(Activity a) {
                    resumed.remove(a);
                    updateScreen(a, false);
                }
                @Override public void onActivitySaveInstanceState(Activity a, Bundle b) {}
                @Override public void onActivityDestroyed(Activity a) {
                    resumed.remove(a);
                }
            });
            registered = true;
        }
    }

    private static void updateScreen(Activity activity, boolean keepOn) {
        if (keepOn) activity.getWindow().addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
        else activity.getWindow().clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON);
    }

    public static void setActive(final Context context, final boolean value) {
        MAIN.post(new Runnable() {
            @Override public void run() { updateActive(context, value); }
        });
    }

    private static void updateActive(Context context, boolean value) {
        initialize(context);
        active = value;
        for (Activity activity : resumed) updateScreen(activity, value);
        if (value) {
            expired = false;
            Intent service = new Intent(application, SessionService.class);
            if (Build.VERSION.SDK_INT >= 26) application.startForegroundService(service);
            else application.startService(service);
        } else {
            MAIN.removeCallbacks(EXPIRY);
            releaseWake();
            application.stopService(new Intent(application, SessionService.class));
        }
    }

    /** Lifecycle initialization only: not an externally accessible data provider. */
    public static final class Initializer extends ContentProvider {
        @Override public boolean onCreate() { initialize(getContext()); return true; }
        @Override public Cursor query(Uri uri, String[] projection, String selection, String[] args, String order) { return null; }
        @Override public String getType(Uri uri) { return null; }
        @Override public Uri insert(Uri uri, ContentValues values) { throw new UnsupportedOperationException(); }
        @Override public int delete(Uri uri, String selection, String[] args) { throw new UnsupportedOperationException(); }
        @Override public int update(Uri uri, ContentValues values, String selection, String[] args) { throw new UnsupportedOperationException(); }
    }

    /** A short selection tick, respecting the user's touch-feedback setting. */
    public static void selectionHaptic(final Context context) {
        MAIN.post(new Runnable() {
            @Override public void run() {
                if (Settings.System.getInt(context.getContentResolver(),
                        Settings.System.HAPTIC_FEEDBACK_ENABLED, 1) == 0) return;
                Vibrator vibrator = (Vibrator) context.getSystemService(Context.VIBRATOR_SERVICE);
                if (vibrator == null || !vibrator.hasVibrator()) return;
                if (Build.VERSION.SDK_INT >= 29) {
                    vibrator.vibrate(VibrationEffect.createPredefined(VibrationEffect.EFFECT_TICK));
                } else if (Build.VERSION.SDK_INT >= 26) {
                    vibrator.vibrate(VibrationEffect.createOneShot(10, VibrationEffect.DEFAULT_AMPLITUDE));
                } else {
                    vibrator.vibrate(10);
                }
            }
        });
    }

    public static int state() { return (background ? 1 : 0) | (expired ? 2 : 0); }

    private static void scheduleExpiry() {
        if (!active || expired) return;
        MAIN.removeCallbacks(EXPIRY);
        long remaining = Math.max(1, GRACE_MS - (SystemClock.elapsedRealtime() - backgroundAt));
        if (wake == null) {
            PowerManager power = (PowerManager) application.getSystemService(POWER_SERVICE);
            wake = power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, application.getPackageName() + ":remote-session");
            wake.setReferenceCounted(false);
        }
        wake.acquire(remaining);
        MAIN.postDelayed(EXPIRY, remaining);
    }

    private static void releaseWake() {
        if (wake != null && wake.isHeld()) wake.release();
    }

    @Override public void onCreate() {
        super.onCreate();
        running = this;
        String channel = "remote-session";
        Notification.Builder builder;
        if (Build.VERSION.SDK_INT >= 26) {
            NotificationManager manager = (NotificationManager) getSystemService(NOTIFICATION_SERVICE);
            manager.createNotificationChannel(new NotificationChannel(channel, "Remote connection", NotificationManager.IMPORTANCE_LOW));
            builder = new Notification.Builder(this, channel);
        } else builder = new Notification.Builder(this);
        Intent launch = getPackageManager().getLaunchIntentForPackage(getPackageName());
        builder.setSmallIcon(android.R.drawable.stat_notify_sync_noanim)
            .setContentTitle("Mirage connection active")
            .setContentText("Kept for up to 2 minutes after switching apps")
            .setCategory(Notification.CATEGORY_SERVICE).setOngoing(true).setOnlyAlertOnce(true)
            .setVisibility(Notification.VISIBILITY_PRIVATE).setShowWhen(false);
        if (launch != null) builder.setContentIntent(PendingIntent.getActivity(this, 0, launch, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE));
        if (Build.VERSION.SDK_INT >= 29) startForeground(29, builder.build(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE);
        else startForeground(29, builder.build());
        if (background) scheduleExpiry();
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        if (!active || expired) stopSelf();
        return START_NOT_STICKY;
    }
    @Override public IBinder onBind(Intent intent) { return null; }
    @Override public void onDestroy() {
        releaseWake();
        if (running == this) running = null;
        if (Build.VERSION.SDK_INT >= 24) stopForeground(STOP_FOREGROUND_REMOVE);
        else stopForeground(true);
        super.onDestroy();
    }
}
