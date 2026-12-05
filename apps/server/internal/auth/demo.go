package auth

import "github.com/martinzachariassen/analytics-mlz-no/apps/server/internal/store"

// DemoUser is who every request is in demo mode (Service.Demo). It is never stored.
var DemoUser = store.User{Provider: "demo", Login: "demo"}
