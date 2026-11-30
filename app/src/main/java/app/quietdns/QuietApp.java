package app.quietdns;

import android.app.Application;
import android.os.Handler;
import android.os.Looper;
import java.util.concurrent.CopyOnWriteArraySet;
import java.util.concurrent.atomic.AtomicBoolean;

public final class QuietApp extends Application {
    enum State { OFF, STARTING, ON }
    final Handler main = new Handler(Looper.getMainLooper());
    final CopyOnWriteArraySet<Runnable> observers = new CopyOnWriteArraySet<>();
    private final AtomicBoolean updatePosted = new AtomicBoolean();
    volatile State state = State.OFF;
    volatile ConnectionMode mode = ConnectionMode.DNS;
    volatile engine.Session torSession;
    int torProgress;
    volatile String error = "";
    Rules rules;
    ActivityLog activity;

    @Override public void onCreate() {
        super.onCreate();
        String saved = getSharedPreferences("service", 0).getString("mode", ConnectionMode.DNS.name());
        try { mode = ConnectionMode.valueOf(saved); }
        catch (IllegalArgumentException ignored) { mode = ConnectionMode.DNS; }
        activity = new ActivityLog(this);
        rules = new Rules(this);
    }

    void setMode(ConnectionMode next) {
        mode = next;
        getSharedPreferences("service", 0).edit().putString("mode", next.name()).apply();
        changed();
    }

    void changed() {
        if (!observers.isEmpty() && updatePosted.compareAndSet(false, true)) {
            main.postDelayed(() -> {
                updatePosted.set(false);
                for (Runnable observer : observers) observer.run();
            }, 220);
        }
    }
}
