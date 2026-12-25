# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

The desktop frontend runs in Wails. A full-screen Bubble Tea terminal and the original Go CLI share the same S3 workflow.

## Users

Operators checking an AWS profile and bucket before permanently removing its contents.

## Product Purpose

Empty a selected bucket, including versions and delete markers, without deleting the bucket itself. Use parallel workers and report partial failures.

## Operating Context

The desktop and full-screen terminal support inspection, explicit review, confirmation, progress and cancellation. Keep the original CLI available. Demo mode must never contact AWS.

## Capabilities and Constraints

CloudWatch data is optional and can lag S3. Provide a switch between object count and storage size. Keep observed times with the estimates. A missing observation is different from zero objects. Do not use estimates to assert that a deletion has completed.

## Brand Commitments

Keep the S3 Nuke name, the README bucket and mushroom cloud in the desktop app, and the UTF-8 bucket in the CLI.

## Product Principles

- Make the target and credential profile easy to verify throughout review.
- Separate inspection from destructive actions.
- Keep the desktop window stationary and allow long content to scroll in its own pane.
- Provide a keyboard path from inspection to cancellation.
