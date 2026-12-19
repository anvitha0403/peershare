# PeerShare

PeerShare is a small file-sharing web app built with Go. I built it to work on file uploads, sessions, access control, and storing files in S3 without passing the file data through the backend.

The app uses SQLite to keep track of files and folders, and S3 to store the actual files.

## What it does

- Users can log in and log out using cookie-based sessions.
- Routes that require a login are protected by authentication middleware.
- Users can browse only folders they own.
- Files can be uploaded, downloaded, and deleted.
- The backend generates presigned S3 URLs so the browser can upload and download files directly.
- S3 object keys include the user ID to keep files organized by owner.

## Tech stack

- Go (`net/http`)
- SQLite
- AWS S3
- HTML, CSS, JavaScript

## File uploads

When a user uploads a file, the backend generates a presigned URL for an S3 object key. The browser then sends the file directly to S3 instead of uploading it through the Go server. File and folder information is kept in SQLite.

Downloads work similarly: the backend checks access and provides a time-limited URL for downloading the file from S3.

## Access control

The app uses cookie-based sessions for login and logout. Authentication middleware protects routes that require a logged-in user, and folder queries are restricted by ownership.

Files are organized in S3 under keys containing the user ID. The key structure helps with organization, but access is enforced by backend authorization checks before issuing presigned URLs.

## Running locally

The backend needs a SQLite database and AWS credentials with access to the S3 bucket. 
