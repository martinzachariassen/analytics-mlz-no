-- For a browser the parser did not know, the stored name could be any part of the user agent, or
-- all of it. Only known names are kept; the rest become unknown.
UPDATE events SET browser = '' WHERE browser NOT IN (
    '',
    'Android browser', 'BlackBerry', 'Brave', 'Chrome', 'Chromium',
    'DuckDuckGo', 'Edge', 'Facebook App', 'Firefox', 'Huawei Browser',
    'Instagram App', 'Internet Explorer', 'Miui Browser', 'NetFront', 'Opera',
    'Opera Mini', 'Opera Touch', 'QQBrowser', 'Safari', 'Samsung Browser',
    'Silk', 'TikTok App', 'UCBrowser', 'Vivaldi', 'Whale',
    'YaBrowser'
);
