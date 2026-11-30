package app.quietdns;

import android.app.*;
import android.content.Intent;
import android.net.VpnService;
import android.os.ParcelFileDescriptor;
import android.system.OsConstants;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import engine.Engine;
import engine.Session;

public final class ProtectionService extends VpnService {
    static final String START = "app.quietdns.START", STOP = "app.quietdns.STOP";
    private static final String DNS = "192.0.2.53", CHANNEL = "protection";
    private static final int NOTICE = 41;
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private QuietApp app;
    private volatile int generation;
    private ConnectionMode mode;
    private NetworkResolver resolver;
    private Session session;
    private TorClient tor;

    @Override public void onCreate() {
        super.onCreate();
        app = (QuietApp) getApplication();
        NotificationChannel channel = new NotificationChannel(CHANNEL, "Protection", NotificationManager.IMPORTANCE_LOW);
        channel.setShowBadge(false);
        getSystemService(NotificationManager.class).createNotificationChannel(channel);
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        String action = intent == null ? null : intent.getAction();
        boolean enabled = getSharedPreferences("service", 0).getBoolean("enabled", false);
        if (STOP.equals(action) || (intent == null && !enabled && !isAlwaysOn())) {
            stopProtection("");
            return START_NOT_STICKY;
        }
        ConnectionMode requested = app.mode;
        if (app.state != QuietApp.State.OFF && requested == mode) {
            startForeground(NOTICE, notification());
            return START_STICKY;
        }
        int token = ++generation;
        mode = requested;
        app.torSession = null;
        app.torProgress = 0;
        app.error = "";
        app.state = QuietApp.State.STARTING;
        startForeground(NOTICE, notification());
        app.changed();
        NetworkResolver next = new NetworkResolver(app, () -> {
            if (generation == token) stopProtection("Android closed the VPN connection.");
        });
        TorClient client = requested.usesTor() ? new TorClient(this, requested, (percent, retry) ->
                app.main.post(() -> torStatus(token, percent, retry))) : null;
        worker.execute(() -> connect(token, next, client));
        return START_STICKY;
    }

    private void connect(int token, NetworkResolver next, TorClient client) {
        try {
            app.rules.awaitFilter();
            if (generation != token) { next.close(); return; }
            Builder builder = new Builder().setSession(client == null ? "QuietDNS" : "QuietDNS • Tor").setMtu(1500)
                    .addAddress("192.0.2.1", 32).addDnsServer(DNS).setBlocking(false).setMetered(false)
                    .setConfigureIntent(openApp());
            if (client == null) {
                builder.addRoute(DNS, 32).allowFamily(OsConstants.AF_INET6);
            } else {
                builder.addAddress("fd42:7175:6965::1", 128).addRoute("0.0.0.0", 0).addRoute("::", 0);
            }
            // The bundled Tor process needs the underlying network to contact its entry relay or bridge.
            builder.addDisallowedApplication(getPackageName());
            try (ParcelFileDescriptor descriptor = builder.establish()) {
                if (descriptor == null) throw new IllegalStateException("VPN permission is needed.");
                Engine.touch();
                Session connected = client == null ? Engine.start(descriptor.detachFd(), DNS, next)
                        : Engine.startTor(descriptor.detachFd(), DNS, next, client.socketPath());
                app.main.post(() -> {
                    if (generation != token) { next.close(); closeTunnel(connected); return; }
                    // Android switches routing when establish() succeeds. Retire the old tunnel afterwards.
                    releaseCurrent();
                    session = connected;
                    resolver = next;
                    tor = client;
                    getSharedPreferences("service", 0).edit().putBoolean("enabled", true).apply();
                    if (client == null) app.state = QuietApp.State.ON;
                    else { app.torSession = connected; client.start(); }
                    refresh();
                });
            }
        } catch (Exception | LinkageError e) {
            next.close();
            app.main.post(() -> {
                if (generation == token) stopProtection("Couldn’t start protection. Check VPN access and try again.");
            });
        }
    }

    private void torStatus(int token, int percent, boolean retry) {
        if (generation != token) return;
        app.torProgress = percent;
        app.state = percent == 100 ? QuietApp.State.ON : QuietApp.State.STARTING;
        app.error = retry ? "Tor disconnected. Traffic is held while it reconnects. You can try a bridge in Connection mode." : "";
        refresh();
    }

    private void refresh() {
        getSystemService(NotificationManager.class).notify(NOTICE, notification());
        app.changed();
    }

    private static void closeTunnel(Session old) {
        if (old != null) new Thread(old::close, "quietdns-close-tunnel").start();
    }

    private void releaseCurrent() {
        app.torSession = null;
        if (tor != null) { tor.close(); tor = null; }
        if (resolver != null) { resolver.close(); resolver = null; }
        closeTunnel(session);
        session = null;
    }

    private void disconnect() {
        generation++;
        releaseCurrent();
        app.state = QuietApp.State.OFF;
        app.torProgress = 0;
        app.activity.flush();
        app.changed();
    }

    private void stopProtection(String message) {
        app.error = message;
        getSharedPreferences("service", 0).edit().putBoolean("enabled", false).apply();
        disconnect();
        stopForeground(STOP_FOREGROUND_REMOVE);
        stopSelf();
    }

    @Override public void onRevoke() { app.main.post(() -> stopProtection("Android disconnected QuietDNS.")); }
    @Override public void onDestroy() { disconnect(); worker.shutdown(); super.onDestroy(); }

    private PendingIntent openApp() {
        return PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private Notification notification() {
        boolean on = app.state == QuietApp.State.ON;
        String title = on ? "DNS protection is on" : "Starting DNS protection";
        if (mode != null && mode.usesTor()) title = on ? "Connected to Tor" : "Connecting to Tor · " + app.torProgress + "%";
        PendingIntent stop = PendingIntent.getService(this, 1,
                new Intent(this, ProtectionService.class).setAction(STOP),
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        return new Notification.Builder(this, CHANNEL).setSmallIcon(R.drawable.ic_notification)
                .setContentTitle(title).setContentText("QuietDNS · Ad and tracker filtering").setContentIntent(openApp())
                .setOnlyAlertOnce(true).setShowWhen(false).setOngoing(true)
                .addAction(new Notification.Action.Builder(null, "Pause", stop).build()).build();
    }
}
