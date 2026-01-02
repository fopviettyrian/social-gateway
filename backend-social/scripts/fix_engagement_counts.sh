#!/bin/bash

# ========================================
# ENGAGEMENT COUNTS FIX SCRIPT
# ========================================
# Purpose: Complete workflow to diagnose and fix engagement counts issue
# Usage: ./fix_engagement_counts.sh [option]
#   Options:
#     verify   - Only run verification (no changes)
#     seed     - Create test data
#     resync   - Resync denormalized counts
#     all      - Run everything (default)

set -e  # Exit on error

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Database connection details
DB_HOST="${DB_HOST:-localhost}"
DB_PORT="${DB_PORT:-5432}"
DB_USER="${DB_USER:-postgres}"
DB_NAME="${DB_NAME:-x18_backend}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo -e "${BLUE}=========================================${NC}"
echo -e "${BLUE}ENGAGEMENT COUNTS DIAGNOSIS & FIX${NC}"
echo -e "${BLUE}=========================================${NC}"
echo ""
echo "Database: $DB_NAME @ $DB_HOST:$DB_PORT"
echo "User: $DB_USER"
echo ""

# Function to run SQL file
run_sql() {
    local sql_file=$1
    local description=$2
    
    echo -e "${YELLOW}Running: $description${NC}"
    echo "SQL file: $sql_file"
    echo ""
    
    if [ ! -f "$sql_file" ]; then
        echo -e "${RED}Error: SQL file not found: $sql_file${NC}"
        exit 1
    fi
    
    psql -h "$DB_HOST" -p "$DB_PORT" -U "$DB_USER" -d "$DB_NAME" -f "$sql_file"
    
    if [ $? -eq 0 ]; then
        echo -e "${GREEN}✓ Success${NC}"
    else
        echo -e "${RED}✗ Failed${NC}"
        exit 1
    fi
    echo ""
}

# Function to test API endpoint
test_feed_endpoint() {
    echo -e "${YELLOW}Testing feed endpoint...${NC}"
    
    # Check if backend is running
    if ! curl -s http://localhost:8080/health > /dev/null 2>&1; then
        echo -e "${RED}Warning: Backend is not running on localhost:8080${NC}"
        echo "Start backend with: cd custom-backend && go run cmd/server/main.go"
        return
    fi
    
    echo "Fetching explore timeline..."
    RESPONSE=$(curl -s http://localhost:8080/api/timeline/explore?limit=5)
    
    # Check if response contains posts with engagement
    echo "$RESPONSE" | jq -r '.[] | "Post ID: \(.id)\n  Likes: \(.likesCount // .likes // 0)\n  Comments: \(.repliesCount // .replies // 0)\n  Bookmarks: \(.bookmarkCount // .bookmarks // 0)\n"' 2>/dev/null || echo "Failed to parse JSON response"
    
    echo -e "${GREEN}✓ API test complete${NC}"
    echo ""
}

# Parse command line argument
ACTION="${1:-all}"

case "$ACTION" in
    verify)
        echo -e "${BLUE}STEP 1: VERIFICATION ONLY${NC}"
        run_sql "$SCRIPT_DIR/verify_engagement_counts.sql" "Engagement counts verification"
        ;;
        
    seed)
        echo -e "${BLUE}STEP 2: SEEDING TEST DATA${NC}"
        run_sql "$SCRIPT_DIR/seed_test_engagement_data.sql" "Creating test engagement data"
        ;;
        
    resync)
        echo -e "${BLUE}STEP 3: RESYNCING COUNTS${NC}"
        run_sql "$SCRIPT_DIR/resync_engagement_counts.sql" "Resyncing denormalized counts"
        ;;
        
    all|*)
        echo -e "${BLUE}Running complete fix workflow...${NC}"
        echo ""
        
        # Step 1: Verify current state
        echo -e "${BLUE}STEP 1: VERIFICATION${NC}"
        echo "========================================="
        run_sql "$SCRIPT_DIR/verify_engagement_counts.sql" "Engagement counts verification"
        
        read -p "Do you want to seed test data? (y/n) " -n 1 -r
        echo
        if [[ $REPLY =~ ^[Yy]$ ]]; then
            echo -e "${BLUE}STEP 2: SEEDING TEST DATA${NC}"
            echo "========================================="
            run_sql "$SCRIPT_DIR/seed_test_engagement_data.sql" "Creating test engagement data"
        fi
        
        read -p "Do you want to resync all denormalized counts? (y/n) " -n 1 -r
        echo
        if [[ $REPLY =~ ^[Yy]$ ]]; then
            echo -e "${BLUE}STEP 3: RESYNCING COUNTS${NC}"
            echo "========================================="
            run_sql "$SCRIPT_DIR/resync_engagement_counts.sql" "Resyncing denormalized counts"
            
            # Step 4: Re-verify after resync
            echo -e "${BLUE}STEP 4: RE-VERIFICATION${NC}"
            echo "========================================="
            run_sql "$SCRIPT_DIR/verify_engagement_counts.sql" "Final verification"
        fi
        
        # Step 5: Test API endpoint
        echo -e "${BLUE}STEP 5: API ENDPOINT TEST${NC}"
        echo "========================================="
        test_feed_endpoint
        ;;
esac

echo -e "${GREEN}=========================================${NC}"
echo -e "${GREEN}ALL STEPS COMPLETED SUCCESSFULLY!${NC}"
echo -e "${GREEN}=========================================${NC}"
echo ""
echo -e "${BLUE}Next steps:${NC}"
echo "1. Restart backend server: cd custom-backend && go run cmd/server/main.go"
echo "2. Test feed in browser: http://localhost:3000"
echo "3. Check console logs for engagement data"
echo ""
echo -e "${BLUE}For further debugging:${NC}"
echo "- Check backend logs: tail -f custom-backend/custom-backend.log"
echo "- Re-run verification: ./fix_engagement_counts.sh verify"
echo ""
