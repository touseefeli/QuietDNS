package app.quietdns;

import android.content.Context;
import android.os.Process;
import org.json.JSONArray;
import org.json.JSONObject;
import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.*;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Runs the upstream Tor client and, when selected, its bundled bridge transport. */
final class TorClient {
    interface Listener { void update(int progress, boolean retrying); }
    private static final Pattern BOOTSTRAP = Pattern.compile("\\bBootstrapped (\\d{1,3})%");
    private final Context context;
    private final ConnectionMode mode;
    private final Listener listener;
    private final File socket;
    private final Thread worker;
    private volatile boolean closed;
    private java.lang.Process process;

    TorClient(Context context, ConnectionMode mode, Listener listener) {
        this.context = context;
        this.mode = mode;
        this.listener = listener;
        socket = new File(new File(context.getNoBackupFilesDir(), "tor"), "s-" + UUID.randomUUID().toString().substring(0, 12));
        worker = new Thread(this::run, "quietdns-tor");
    }

    String socketPath() { return socket.getAbsolutePath(); }
    void start() { worker.start(); }

    private List<String> command() throws Exception {
        File data = socket.getParentFile();
        if (!data.isDirectory() && !data.mkdirs()) throw new IOException("Cannot open Tor directory");
        android.system.Os.chmod(data.getAbsolutePath(), 0700);
        File libraries = new File(context.getApplicationInfo().nativeLibraryDir);
        List<String> args = new ArrayList<>(Arrays.asList(new File(libraries, "libTor.so").toString(),
                "--ClientOnly", "1", "--DataDirectory", data.toString(), "--AvoidDiskWrites", "1",
                "--SocksPort", "unix:" + socketPath() + " IPv6Traffic", "--SafeLogging", "1", "--Log", "notice stdout",
                "--__OwningControllerProcess", Integer.toString(Process.myPid())));
        if (mode.transport != null) {
            args.addAll(Arrays.asList("--UseBridges", "1", "--ClientTransportPlugin",
                    mode.transport + " exec " + new File(libraries, "liblyrebird.so")));
            try (BufferedReader in = new BufferedReader(new InputStreamReader(
                    context.getAssets().open("tor-bridges.json"), StandardCharsets.UTF_8))) {
                StringBuilder json = new StringBuilder();
                String line;
                while ((line = in.readLine()) != null) json.append(line);
                JSONArray bridges = new JSONObject(json.toString()).getJSONObject("bridges").getJSONArray(mode.transport);
                if (bridges.length() == 0) throw new IOException("No bundled bridges");
                for (int i = 0; i < bridges.length(); i++) {
                    args.add("--Bridge");
                    args.add(bridges.getString(i));
                }
            }
        }
        return args;
    }

    private void run() {
        long retryMillis = 2000;
        try {
            while (!closed) {
                try {
                    List<String> args = command();
                    java.lang.Process running;
                    synchronized (this) {
                        if (closed) return;
                        running = new ProcessBuilder(args).redirectErrorStream(true).start();
                        process = running;
                    }
                    try (BufferedReader log = new BufferedReader(new InputStreamReader(running.getInputStream(), StandardCharsets.UTF_8))) {
                        String line;
                        while (!closed && (line = log.readLine()) != null) {
                            Matcher match = BOOTSTRAP.matcher(line);
                            if (match.find()) {
                                int percent = Math.min(100, Integer.parseInt(match.group(1)));
                                if (percent == 100) retryMillis = 2000;
                                listener.update(percent, false);
                            }
                        }
                    }
                } catch (Exception ignored) {
                    // Connection status is shown in the app. Never store Tor logs or destinations.
                } finally {
                    synchronized (this) {
                        if (process != null && process.isAlive()) process.destroyForcibly();
                        process = null;
                    }
                    socket.delete();
                }
                if (closed) break;
                listener.update(0, true);
                Thread.sleep(retryMillis);
                retryMillis = Math.min(30000, retryMillis * 2);
            }
        } catch (InterruptedException ignored) { Thread.currentThread().interrupt(); }
    }

    synchronized void close() {
        closed = true;
        if (process != null) process.destroy();
        worker.interrupt();
    }
}
