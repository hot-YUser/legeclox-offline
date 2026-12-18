package com.legeclo.offline;

import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

public final class CoreApiClient {
    private static final int TIMEOUT_MS = 8000;

    public static boolean waitReady(int port, long maxWaitMs) {
        long deadline = System.currentTimeMillis() + maxWaitMs;
        while (System.currentTimeMillis() < deadline) {
            try {
                byte[] b = getBytes(port, "/console/api/status", 1000);
                if (b != null && b.length > 2) return true;
            } catch (Throwable ignored) {
            }
            try {
                Thread.sleep(60);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                return false;
            }
        }
        return false;
    }

    public static JSONObject getJson(int port, String path) throws Exception {
        byte[] b = getBytes(port, path, TIMEOUT_MS);
        return new JSONObject(new String(b, StandardCharsets.UTF_8));
    }

    public static JSONObject postJson(int port, String path, String body) throws Exception {
        byte[] raw = postBytes(port, path, body != null ? body.getBytes(StandardCharsets.UTF_8) : new byte[0]);
        return new JSONObject(new String(raw, StandardCharsets.UTF_8));
    }

    public static byte[] getBytes(int port, String path, int timeoutMs) throws Exception {
        HttpURLConnection conn = (HttpURLConnection) new URL("http://127.0.0.1:" + port + path).openConnection();
        conn.setConnectTimeout(timeoutMs);
        conn.setReadTimeout(timeoutMs);
        conn.setRequestMethod("GET");
        try {
            int code = conn.getResponseCode();
            InputStream is = (code >= 200 && code < 400) ? conn.getInputStream() : conn.getErrorStream();
            if (is == null) throw new Exception("HTTP " + code);
            byte[] out = readAll(is);
            if (code < 200 || code >= 300) throw new Exception("HTTP " + code + ": " + new String(out, StandardCharsets.UTF_8));
            return out;
        } finally {
            conn.disconnect();
        }
    }

    public static byte[] postBytes(int port, String path, byte[] body) throws Exception {
        HttpURLConnection conn = (HttpURLConnection) new URL("http://127.0.0.1:" + port + path).openConnection();
        conn.setConnectTimeout(TIMEOUT_MS);
        conn.setReadTimeout(30000);
        conn.setRequestMethod("POST");
        conn.setDoOutput(true);
        conn.setRequestProperty("Content-Type", "application/json; charset=utf-8");
        try {
            OutputStream os = conn.getOutputStream();
            try {
                if (body != null && body.length > 0) os.write(body);
                os.flush();
            } finally {
                os.close();
            }
            int code = conn.getResponseCode();
            InputStream is = (code >= 200 && code < 400) ? conn.getInputStream() : conn.getErrorStream();
            byte[] out = is != null ? readAll(is) : new byte[0];
            if (code < 200 || code >= 300) throw new Exception("HTTP " + code + ": " + new String(out, StandardCharsets.UTF_8));
            return out;
        } finally {
            conn.disconnect();
        }
    }

    private static byte[] readAll(InputStream is) throws Exception {
        try {
            ByteArrayOutputStream bos = new ByteArrayOutputStream();
            byte[] buf = new byte[16384];
            int n;
            while ((n = is.read(buf)) > 0) bos.write(buf, 0, n);
            return bos.toByteArray();
        } finally {
            is.close();
        }
    }
}
