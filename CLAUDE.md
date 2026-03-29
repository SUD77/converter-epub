# Project: EPUB to PDF Converter Web App

## 🎯 Project Overview
We are building a lightweight, fast, and user-friendly web application that allows users to upload `.epub` files and convert them into beautifully formatted `.pdf` files. It will run locally.

## 🛠️ Tech Stack
* **Frontend:** Vanilla HTML/JavaScript + Tailwind CSS (via CDN for simplicity).
* **Backend:** Go (Golang) using the standard `net/http` library.
* **Conversion Engine:** Calibre CLI (`ebook-convert`). The Go backend will execute this via `os/exec`.
* **Hosting/Deployment:** Localhost only.

## ✨ Core Features
1.  **File Upload:** A clear drag-and-drop interface for uploading `.epub` files (max size limit: 50MB).
2.  **Conversion Processing:** The Go backend will receive the file, save it to a temporary directory, and execute the Calibre `ebook-convert` command to generate the PDF.
3.  **Progress Indicator:** Real-time feedback or a loading state for the user on the frontend during the upload and conversion process.
4.  **Download & Cleanup:** Provide a direct download link upon completion. Ensure the Go backend immediately deletes both the temporary `.epub` and `.pdf` files from the local disk after the user downloads it to prevent clutter.

## 🎨 UI/UX Guidelines
* Keep the design minimalist and focused entirely on the core utility: the conversion tool.
* Ensure full mobile responsiveness.
* Include clear, friendly error handling for unsupported file types, oversized files, or corrupted EPUBs.

## 🤖 AI Assistant Instructions (How you should help me)
* **Code Style:** Write clean, modular Go code. Use standard Go idioms and document the functions.
* **Step-by-Step Execution:** Please do not write the entire application at once. Let's tackle this iteratively in the following order:
    1. Scaffold the Go backend and basic API endpoints (serve the HTML page, handle the file upload).
    2. Write the Go logic to safely save the uploaded file and execute the `ebook-convert` command.
    3. Build the frontend UI and wire up the file upload pipeline via `fetch`.
    4. Polish the UI, add error handling, and implement the local server cleanup logic.
* **Prerequisites Check:** Before writing the conversion logic, remind me that I need to have Calibre installed on my machine and available in my system PATH.
* **Security & Pathing:** Ensure the file paths used in `os/exec` are secure and handle spaces or special characters in the uploaded filenames properly.