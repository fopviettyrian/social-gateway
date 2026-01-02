#!/bin/bash

# Grant admin role to trantienphuc@gmail.com
# Usage: ./grant_admin_trantienphuc.sh

echo "🔐 Granting admin role to trantienphuc@gmail.com"
echo "================================================"
echo ""

# Database connection details
DB_HOST="ls-69057322a60e97e4e1cdaef477c7935317dd7dbe.c6ryeissg3eu.us-east-1.rds.amazonaws.com"
DB_PORT="5432"
DB_USER="dbadmin"
DB_NAME="tyriantrade"
DB_PASSWORD="TyrianTrade2024SecurePass"

# Execute SQL script
PGPASSWORD=$DB_PASSWORD psql \
  -h $DB_HOST \
  -p $DB_PORT \
  -U $DB_USER \
  -d $DB_NAME \
  -f grant_admin_trantienphuc.sql

echo ""
echo "✅ Done! Check the output above to verify the update."
