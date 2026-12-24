package com.kj.fstvsettings;

import android.app.Activity;
import android.content.ComponentName;
import android.content.Intent;
import android.os.Bundle;
import android.view.View;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

/**
 * Minimal TV Settings hub for Fire OS.
 *
 * Fire OS resolves the standard android.settings.SETTINGS intent to
 * com.amazon.tv.settings.v2/.compliance.CTSDummySettingsHandler, which is a no-op.
 * This activity catches that intent and opens the Settings pages that Fire OS leaves
 * accessible to unprivileged apps.
 */
public class SettingsHubActivity extends Activity {

    private static final String[][] ITEMS = {
        {"My Fire TV / Device", "android.settings.DEVICE_INFO_SETTINGS", null},
        {"Network & Wi-Fi", "android.settings.WIFI_SETTINGS", null},
        {"Applications", "android.settings.APPLICATION_SETTINGS", null},
        {"Controllers & Bluetooth", null,
            "com.amazon.tv.settings.v2/.tv.controllers_bluetooth_devices.ControllersAndBluetoothActivity"}
    };

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        setTitle("TV Settings");

        LinearLayout root = new LinearLayout(this);
        root.setOrientation(LinearLayout.VERTICAL);
        int pad = dp(36);
        root.setPadding(pad, pad, pad, pad);

        TextView header = new TextView(this);
        header.setText("Fire TV Settings");
        header.setTextSize(28);
        header.setPadding(0, 0, 0, dp(16));
        root.addView(header);

        for (final String[] item : ITEMS) {
            Button b = new Button(this);
            b.setText(item[0]);
            b.setTextSize(20);
            b.setAllCaps(false);
            b.setFocusable(true);
            b.setOnClickListener(new View.OnClickListener() {
                @Override
                public void onClick(View v) {
                    open(item);
                }
            });
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(
                    LinearLayout.LayoutParams.MATCH_PARENT,
                    LinearLayout.LayoutParams.WRAP_CONTENT);
            lp.setMargins(0, dp(6), 0, dp(6));
            root.addView(b, lp);
        }

        setContentView(root);
    }

    private int dp(int v) {
        return Math.round(v * getResources().getDisplayMetrics().density);
    }

    private void open(String[] item) {
        Intent intent;
        if (item[1] != null) {
            intent = new Intent(item[1]);
        } else {
            ComponentName cn = ComponentName.unflattenFromString(item[2]);
            intent = new Intent().setComponent(cn);
        }
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        try {
            startActivity(intent);
        } catch (Exception e) {
            Toast.makeText(this, "Could not open " + item[0] + ": " + e.getMessage(),
                    Toast.LENGTH_LONG).show();
        }
    }
}
