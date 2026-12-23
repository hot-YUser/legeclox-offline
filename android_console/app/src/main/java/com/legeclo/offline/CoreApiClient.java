package com.legeclo.offline;

import org.json.JSONException;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;

public final class CoreApiClient {
    private static final int TIMEOUT_MS = 8000;

    public static final class HttpResult {
        public final int statusCode;
        public final JSONObject json;
        public final String rawText;

        public HttpResult(int statusCode, JSONObject json, String rawText) {
            this.statusCode = statusCode;
            this.json = json;
            this.rawText = rawText;
        }
    }

    public static boolean waitReady(int port, long maxWaitMs) {
        long deadline = System.currentTimeMillis() + maxWaitMs;
        while (System.currentTimeMillis() < deadline) {
            try {
                byte[] b = getBytes(port, "/console/api/status", 1000);
                if (b != null && b.length > 2) return true;
            } catch (IOException ignored) {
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

    public static JSONObject getJson(int port, String path) throws IOException, JSONException {
        byte[] b = getBytes(port, path, TIMEOUT_MS);
        return new JSONObject(new String(b, StandardCharsets.UTF_8));
    }

    public static JSONObject postJson(int port, String path, String body) throws IOException, JSONException {
        byte[] raw = postBytes(port, path, body != null ? body.getBytes(StandardCharsets.UTF_8) : new byte[0]);
        return new JSONObject(new String(raw, StandardCharsets.UTF_8));
    }

    public static HttpResult postJsonWithStatus(int port, String path, String body) throws IOException {
        byte[] payload = body != null ? body.getBytes(StandardCharsets.UTF_8) : new byte[0];
        return postRawBytesWithStatus(port, path, payload, "application/json; charset=utf-8");
    }

    public static HttpResult postRawBytesWithStatus(
            int port,
            String path,
            byte[] payload,
            String contentType
    ) throws IOException {
        byte[] body = payload != null ? payload : new byte[0];
        HttpURLConnection conn = (HttpURLConnection) new URL("http://127.0.0.1:" + port + path).openConnection();
        conn.setConnectTimeout(TIMEOUT_MS);
        conn.setReadTimeout(60000);
        conn.setRequestMethod("POST");
        conn.setDoOutput(true);
        conn.setRequestProperty(
                "Content-Type",
                contentType != null ? contentType : "application/octet-stream"
        );
        try {
            OutputStream os = conn.getOutputStream();
            try {
                if (body.length > 0) os.write(body);
                os.flush();
            } finally {
                os.close();
            }
            int code = conn.getResponseCode();
            InputStream is = (code >= 200 && code < 400) ? conn.getInputStream() : conn.getErrorStream();
            byte[] out = is != null ? readAll(is) : new byte[0];
            String text = new String(out, StandardCharsets.UTF_8);
            JSONObject obj;
            try {
                obj = text.isEmpty() ? new JSONObject() : new JSONObject(text);
            } catch (JSONException t) {
                obj = new JSONObject();
            }
            return new HttpResult(code, obj, text);
        } finally {
            conn.disconnect();
        }
    }

    public static byte[] getBytes(int port, String path, int timeoutMs) throws IOException {
        HttpURLConnection conn = (HttpURLConnection) new URL("http://127.0.0.1:" + port + path).openConnection();
        conn.setConnectTimeout(timeoutMs);
        conn.setReadTimeout(timeoutMs);
        conn.setRequestMethod("GET");
        try {
            int code = conn.getResponseCode();
            InputStream is = (code >= 200 && code < 400) ? conn.getInputStream() : conn.getErrorStream();
            if (is == null) throw new IOException("HTTP " + code);
            byte[] out = readAll(is);
            if (code < 200 || code >= 300) {
                throw new IOException("HTTP " + code + ": " + new String(out, StandardCharsets.UTF_8));
            }
            return out;
        } finally {
            conn.disconnect();
        }
    }

    public static byte[] postBytes(int port, String path, byte[] body) throws IOException {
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
            if (code < 200 || code >= 300) {
                throw new IOException("HTTP " + code + ": " + new String(out, StandardCharsets.UTF_8));
            }
            return out;
        } finally {
            conn.disconnect();
        }
    }

    private static byte[] readAll(InputStream is) throws IOException {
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
