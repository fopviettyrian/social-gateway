# Apple Domain Verification File

## ⚠️ IMPORTANT: Action Required

The file `apple-developer-domain-association.txt` must be downloaded from Apple Developer Console and placed in this directory.

## Steps to Add the File:

### 1. Go to Apple Developer Console
Open: https://developer.apple.com/account/resources/identifiers/list/serviceId

### 2. Find Your Service ID
Look for: **`com.tyriantrade.web`**

### 3. Configure Sign In with Apple
- Click on `com.tyriantrade.web`
- Click "Edit"
- Click "Configure" next to "Sign In with Apple"

### 4. Add/Verify Domain
Under "Domains and Subdomains", you should see:
```
api.social.tyriantrade.com
```

Click **"Download"** or **"Verify"** button next to the domain.

### 5. Download the Verification File
Apple will provide a file named:
```
apple-developer-domain-association.txt
```

### 6. Place File Here
Download the file and place it in this directory:
```
custom-backend/.well-known/apple-developer-domain-association.txt
```

### 7. Commit and Deploy
```bash
git add custom-backend/.well-known/apple-developer-domain-association.txt
git commit -m "Add Apple domain verification file"
git push origin main
```

### 8. Wait for Deployment
GitHub Actions will automatically deploy the backend with the verification file.

### 9. Verify the File is Accessible
Check that the file is available at:
```
https://api.social.tyriantrade.com/.well-known/apple-developer-domain-association.txt
```

### 10. Complete Verification in Apple Developer Console
Go back to Apple Developer Console and click **"Verify"** button. Apple will check if the file is accessible.

## What This File Does

This file proves to Apple that you own the domain `api.social.tyriantrade.com`. Apple requires this verification before allowing Sign In with Apple to work on your domain.

## File Format

The file is a JSON file that looks like this:
```json
{
  "applinks": {
    "apps": [],
    "details": []
  },
  "webcredentials": {
    "apps": ["CYAMCL7B32.com.tyriantrade.web"]
  }
}
```

The exact content will be provided by Apple when you download it.

## Backend Route

The file is automatically served by our backend at:
- Route: `GET /.well-known/apple-developer-domain-association.txt`
- Location: Configured in `custom-backend/cmd/server/main.go`
- Serves from: `custom-backend/.well-known/apple-developer-domain-association.txt`

## Need Help?

If you have questions, refer to:
- `APPLE_OAUTH_DOMAIN_VERIFICATION_GUIDE.md` in the root directory
- Apple's documentation: https://developer.apple.com/documentation/sign_in_with_apple
