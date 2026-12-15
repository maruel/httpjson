# Pending httpjson release notes

## Breaking changes

- Go 1.27.3 or later is required.

## Features

- `Error.Header` holds the response headers, such as `Retry-After`. `Client.Get` and `Client.Post` return no
  response, so a caller could not read them.
