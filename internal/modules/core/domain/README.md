# Core domain

`internal/modules/core/domain` defines pure business entities, constructors, validation invariants, and domain errors for `User` (`user_domain.go`) and `Todo` (`todo.go`), plus the `user.created.v1` domain event payload in `events/` (`user_created.go`). It has zero transport or persistence dependencies.

