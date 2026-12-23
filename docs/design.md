# Addis Eats Backend: Design Document

## 1. Scope

Addis Eats is a food-delivery API for Addis Ababa. Customers order dishes from restaurants, restaurants prepare them, and couriers deliver them, and each role sees only its own orders.

**In scope:** dish catalogue, ordering, the order lifecycle, authentication and authorisation, dish images, order notifications, and a live status stream.

**Should (optional):** complaint intake, image resizing, a second notification channel.

**Out of scope, deliberately:**

| Omission | Reason |
|---|---|
| Payment | TeleBirr is modelled (phone format, integer santim) but never called. Taking real money needs compliance work far beyond this project. |
| A real database | Data is held in memory behind store interfaces, so a database can replace it later without touching handlers. |
| Multi-instance deployment | The WebSocket hub, rate limiter and refresh tokens live in one process's memory. A second instance would not share them. |
| A support assistant | It needs a provider key and adds a failure mode for little value. A complaint, if built, is stored as `uncategorised`. |

## 2. Users and the order lifecycle

| Role | Needs to | Which implies |
|---|---|---|
| Almaz, customer | Browse dishes, place an order, watch it, cancel it while pending. | Public catalogue, authenticated write, scoped list, a state rule. |
| Dawit, courier | See orders ready for pickup, take one, mark it on the way and delivered. | A different scope on the same collection, and a transition rule. |
| Kategna, restaurant | Manage its own dishes, see its orders, accept or reject. | Ownership on dishes, a third scope, a second transition rule. |
| The operator | Know it is running, and find one request in a log. | Health check, structured logs, a request id. |

Three roles, one collection, three meanings of "my orders".

**States:** `pending`, `accepted`, `preparing`, `on_the_way`, `delivered`, `cancelled`. A restaurant rejecting an order is a move to `cancelled`.

**Transition table.** Every move not listed is refused with 422 about state, never 403, because the route permits the caller and the move is what is illegal.

| From | To | Role | Meaning |
|---|---|---|---|
| pending | accepted | restaurant | Accept |
| pending | cancelled | restaurant | Reject |
| pending | cancelled | customer | Cancel |
| accepted | preparing | restaurant | Start cooking |
| preparing | on_the_way | courier | Pick up (sets `courier_id` if empty) |
| on_the_way | delivered | courier | Deliver |

`delivered` and `cancelled` are final. A courier may take an order only from `preparing` with no courier yet, and after that only that courier may move it.

## 3. The endpoint contract

| Endpoint | Who | Purpose |
|---|---|---|
| `GET /v1/healthcheck` | public | Readiness. |
| `POST /v1/auth/login` | public | Credentials for a token pair. |
| `POST /v1/auth/refresh` | public | Rotate a refresh token. |
| `GET /v1/dishes` | public | Catalogue, filtered, sorted, paged. |
| `GET /v1/dishes/{id}` | public | One dish. |
| `POST /v1/dishes` | restaurant | Add a dish to its own menu. |
| `PATCH /v1/dishes/{id}` | restaurant | Edit its own dish (including `is_available`). |
| `POST /v1/dishes/{id}/image` | restaurant | Upload an image for its own dish. |
| `POST /v1/orders` | customer | Place an order. |
| `GET /v1/orders` | authed | Own orders, scoped by role. |
| `GET /v1/orders/{id}` | authed | One order, if it is yours. |
| `PATCH /v1/orders/{id}` | authed | A status transition, if permitted. |
| `POST /v1/complaints` | customer | A complaint (Should). |
| `GET /v1/orders/{id}/stream` | authed | Live status over a WebSocket. |

Supporting endpoints: `GET /v1/dishes/{id}/image` (public image read), `POST /v1/stream/ticket` (short-lived ticket for the WebSocket), `GET /v1/metrics`, `GET /swagger/`.

**Status matrix.** Seven codes, and the layer that decides each.

| Code | Means | Decided by |
|---|---|---|
| 200 / 201 | It worked. 201 only when something was created. | The handler, through `writeJSON`. |
| 400 | Malformed: bad JSON, unknown field, body over 1 MB. | The decoder, before validation. |
| 401 | No identity: missing, malformed or expired token. | `requireAuth`. |
| 403 | Wrong kind of user for this route. | `requireRole`. |
| 404 | Not found, or not yours. Indistinguishable. | The handler, after the policy check. |
| 422 | Well-formed and wrong, including illegal transitions. | The validator and the domain. |
| 429 | Too many requests, with `Retry-After`. | The rate limiter. |

### POST /v1/orders

```
Auth:     customer
Request:  { "area": "Bole",
            "items": [{ "dish_id": "d2", "quantity": 2 }] }
Notes:    the phone comes from the user record behind the token, never the body.
          the total and its three components are computed, never accepted.
          every dish must belong to the same restaurant.

Success:  201 { "data": { order } } + Location: /v1/orders/{id}

Failures: 400 malformed JSON, unknown field, body over 1 MB
          401 no or bad token
          403 a courier or restaurant tried
          422 bad area, empty items, quantity outside 1..20, unknown dish_id,
              dishes from two restaurants, unavailable dish   -> fields object
          429 rate limit                                      -> Retry-After
          500 store failure                                   -> no detail
```

Money, in integer santim: `subtotal = sum(unit_santim x quantity)`; `service = subtotal x 5 / 100`, truncated; `delivery = area fee`, or 0 when `subtotal >= 50000`; `total = subtotal + delivery + service`.

### PATCH /v1/orders/{id}

```
Auth:     any authenticated role (legality is the domain's decision)
Request:  { "status": "cancelled" }      the only field; unknown fields are 400
Notes:    the order's total, owner and courier can never come from a body.

Success:  200 { "data": { order } }

Failures: 400 malformed JSON, unknown field, body over 1 MB
          401 no or bad token
          404 order missing, or not yours (indistinguishable)
          422 unknown status value, or an illegal move
              -> fields.status "cannot move from X to Y"
          429 rate limit
          500 store failure
```

This route never returns 403. Check order: existence, then ownership, then legality.

## 4. The data model

```
User       id, phone, role, password_hash
Dish       id, restaurant_id, name, price_santim, is_fasting, is_available,
           image_key, image_type
Order      id, user_id, courier_id?, restaurant_id, area, phone, status,
           subtotal_santim, delivery_santim, service_santim, total_santim, created_at
OrderItem  dish_id, name, quantity, unit_santim          (owned by the order)
Complaint  id, order_id, user_id, text, category, created_at     (Should)
RefreshToken, StreamTicket   hash, user_id, expires_at           (auth and stream storage)
```

Four modelling decisions: `unit_santim` is copied onto the order item so a price change never rewrites history; the three fee components are stored beside the total so a receipt can be explained; `courier_id` is nullable because an order exists before a courier does; the two token types are storage, not domain.

| Relationship | Cardinality | Consequence |
|---|---|---|
| User places Order | one to many | `GET /v1/orders` scopes on `user_id` for a customer. |
| Courier carries Order | one to many, optional | Courier scope uses `courier_id`. |
| Restaurant owns Dish and receives Order | one to many | Ownership check on every dish write; restaurant scope uses `restaurant_id`. |
| Order contains OrderItem | one to many, owned | No `/v1/order-items`. Items are part of the order. |
| OrderItem references Dish | many to one | A dish is never deleted; `is_available=false` hides it from the catalogue. |
| Order has Complaint | one to many | A complaint without an order is refused. |

| Must always be true | Enforced by | Violation is |
|---|---|---|
| An order has at least one item. | The validator. | 422 `fields.items` |
| `total = subtotal + delivery + service`. | The domain, on construction. | Impossible, it is computed. |
| Money is a non-negative integer. | The type, and validation. | 422, or a compile error. |
| A status change follows the transition table. | The domain. | 422 about state |
| Only the owner may read an order. | The policy layer. | 404 |
| All items in an order belong to one restaurant. | The handler, while building the order. | 422 `fields.items` |
| A phone is a valid Ethiopian mobile. | The validator, after normalising. | 422 `fields.phone` |
| An image key belongs to exactly one dish. | The upload handler. | The old key is deleted. |

**Store contract.** A filter is a struct, a page returns its total, and errors are domain errors such as `ErrNotFound`, so replacing the in-memory store with a database changes no handler.

```go
type Store interface {
	Create(o *Order) error
	ByID(id string) (Order, error)
	Page(f Filter, page, limit int) ([]Order, int, error)
	UpdateStatus(id string, to Status, courierID string) (Order, error)
}
```

## 5. Architecture

| Layer | Lives in | Knows about |
|---|---|---|
| Transport | `cmd/api`: routes, middleware, handlers | HTTP, JSON, status codes. No business rules. |
| Policy | `cmd/api/policy.go` | Claims and domain objects. Answers may-this-person. |
| Domain | `internal/order`, `internal/menu`, `internal/user`, `internal/delivery`, `internal/validator` | The rules. Nothing about HTTP. |
| Store | The `Store` and `DishReader` interfaces and their in-memory implementations | Persistence. Returns domain types and errors. |
| Services | `internal/auth`, `storage`, `upload`, `notify`, `stream` | The outside world, each behind an interface. |

Dependencies point inward and downward. The domain imports nothing from `cmd`. Within the domain, `user` is a leaf package and `order` imports it for `Role` and `Phone`.

**One request, traced:** `PATCH /v1/orders/{id}` with `{"status": "cancelled"}`

```
 1  recoverPanic, requestID, logRequest, secureHeaders, enableCORS
 2  rateLimit                           -> 429 if exhausted
 3  requireAuth                         -> 401 if no valid token
 4  handler: size cap, decode, validate -> 400 or 422
 5  orders.ByID                         -> 404 if missing
 6  policy.canModify(claims, order)     -> 404 if not yours
 7  order.CanTransition(from, to, role) -> 422 if illegal
 8  orders.UpdateStatus                 -> 500 if it fails
 9  hub.ToUser                          (best effort, never blocks)
10  app.background(notify)              (best effort, may fail silently)
11  writeJSON 200 { "data": order }
12  logRequest emits one line with status and duration
```

**Non-functional requirements**

| Property | Target | How it is checked |
|---|---|---|
| Latency | A read under 50 ms locally. | `curl -w "%{time_total}"` against the catalogue. |
| Throughput | 200 requests, 20 concurrent, no 500s. | A short load loop, run before the demo. |
| Recovery | A panic never kills the process. | The `recoverPanic` middleware. |
| Shutdown | Clean exit within twenty seconds. | Send SIGTERM and time it. |
| Security | The nine-check audit, passing. | A written checklist run before and after the last feature. |
| Observability | One structured line per request, with an id. | Reading the log during the demo. |

## 6. Plan

Every piece of work, classified.

| Work | Class |
|---|---|
| Dish ownership, `POST /v1/dishes`, `PATCH /v1/dishes/{id}` | Must |
| Orders from `items` with quantity; phone taken from the user record | Must |
| Fee components stored as integers (subtotal, delivery, service, total) | Must |
| Six-state lifecycle with a role-aware transition map | Must |
| Restaurant scope on orders, via `restaurant_id` | Must |
| Size cap on every write route, including `PATCH /v1/orders/{id}` | Must |
| `JWT_SECRET` and `CORS_ORIGINS` required at startup, failing loudly | Must |
| `GET /v1/healthcheck` | Must |
| `POST /v1/complaints` | Should |
| `context.Context` on every store method | Should |
| Image resizing, a second notification channel | Should |
| Payment, a real database, multi-instance, a support assistant | Will not |

| Day | Build | Done when |
|---|---|---|
| 1 | Dishes (create, edit), orders (items, fee components), the role-aware transition map and PATCH, the three-way scoped list. | `gofmt -l .`, `go vet ./...` and `go build ./...` are clean; every Must endpoint answers as specified by curl or Postman. |
| 2 | Required configuration that fails loudly, the size cap on PATCH, the nine-check audit run before and after, one feature (image upload) with its failure path demonstrated. | The audit shows no findings; wrong role is 403, wrong object is 404; unsetting `JWT_SECRET` refuses to start. |
| 3 | Swagger regenerated, README, decisions table, rehearsal. | A fresh clone runs from the README. |
| 4 | Nothing. Review and assessment. | You are reading, not typing. |

## 7. Implementation map: design to code

Each slice ends in one commit.

**Package rule first.** `order` needs `user.Role` for `CanTransition`, so `user` must not import `order`. `Phone` therefore lives in `internal/user/phone.go`, not `internal/order/phone.go`. Files touched: `order/phone.go` (moved), `user/phone.go`, `user/user.go`, `user/memory.go`, `order/order.go`.

| Slice | Endpoint or rule | Files |
|---|---|---|
| 1 | `POST /v1/dishes` | `internal/menu/menu.go` (`RestaurantID`, `IsAvailable`, `Create` on `DishReader`), `internal/menu/memory.go` (`Create`, seeded owners), `cmd/api/menu.go` (`createDish`, `createDishRequest`), `cmd/api/routes.go` |
| 1 | `PATCH /v1/dishes/{id}` | `internal/menu/memory.go` (`Update`), `cmd/api/menu.go` (`updateDish`, a request struct holding only the editable fields), `cmd/api/policy.go` (`canModifyDish` checks `d.RestaurantID == claims.Subject`), `cmd/api/routes.go`. `uploads.go` calls `canModifyDish`, so image upload gets the same ownership rule. |
| 1 | Catalogue hides unavailable dishes | `internal/menu/memory.go` (`Page`, `All`) |
| 1 | `GET /v1/healthcheck` | `cmd/api/routes.go` (route renamed; the `health` handler is unchanged) |
| 2 | `POST /v1/orders` with items and quantity | `internal/order/order.go` (`OrderItem`, `RestaurantID`, the fee fields, `ComputeTotal` in integer arithmetic), `cmd/api/orders.go` (`createOrderRequest` and `Validate`, phone from the user record), `internal/order/memory.go`, `cmd/api/doc_types.go` |
| 2 | `GET /v1/orders/{id}` | `cmd/api/policy.go` (`canView` uses `RestaurantID` and the courier rule) |
| 3 | Transitions as data | `internal/order/status.go` (states `accepted` and `on_the_way`; the `allowed` map and `CanTransition`), `internal/order/memory.go` (`UpdateStatus` takes the courier id and no longer judges legality) |
| 3 | `PATCH /v1/orders/{id}` | `cmd/api/orders.go` (`patchOrder`: size cap, decode, validate, `ByID`, `canModify`, `CanTransition`, `UpdateStatus`), `cmd/api/errors.go` (an illegal transition maps to 422 with `fields.status`) |
| 4 | `GET /v1/orders` scoped three ways | `internal/order/filter.go` (`RestaurantID`), `internal/order/memory.go` (`Page` scope, including the courier rule), `cmd/api/orders.go` (`listOrders` gains the restaurant case) |
| Hardening | Configuration fails loudly | `cmd/api/main.go` (`JWT_SECRET` and `CORS_ORIGINS` required; log the missing variable and exit with status 1) |
| Hardening | Audit | `cmd/api/stream.go` and `cmd/api/uploads.go` are checked against the nine checks |
| Should | `POST /v1/complaints` | New `internal/complaint` package (type, store, memory), `cmd/api/complaints.go`, `cmd/api/routes.go` |
| Should | Context on stores | One mechanical commit across `internal/*/memory.go` and every handler call site |
