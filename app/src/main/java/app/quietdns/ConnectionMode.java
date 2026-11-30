package app.quietdns;

enum ConnectionMode {
    DNS("DNS filtering", "Filter ad and tracker domains using your network’s DNS.", null),
    TOR("Tor", "Reach websites through the free Tor network.", null),
    SNOWFLAKE("Tor with Snowflake", "Try this built-in bridge if Tor cannot connect directly.", "snowflake"),
    OBFS4("Tor with obfs4", "Use a different set of built-in bridges if Snowflake is slow or unavailable.", "obfs4");

    final String title, description, transport;

    ConnectionMode(String title, String description, String transport) {
        this.title = title;
        this.description = description;
        this.transport = transport;
    }

    boolean usesTor() { return this != DNS; }
}
