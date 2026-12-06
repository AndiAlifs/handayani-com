package handlers

// PayComponent master + per-employee component assignment (manager-only).
// Bare JSON bodies, camelCase.

import (
	"errors"
	"net/http"

	"handayani-core/database"
	"handayani-core/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ListPayComponents(c *gin.Context) {
	items := make([]models.PayComponent, 0)
	if err := database.DB.Order("id").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list components"})
		return
	}
	c.JSON(http.StatusOK, items)
}

func CreatePayComponent(c *gin.Context) {
	var pc models.PayComponent
	if err := c.ShouldBindJSON(&pc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if pc.Code == "" || pc.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code and name are required"})
		return
	}
	if !isOneOf(pc.ComponentType, validComponentType...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid componentType"})
		return
	}
	if pc.DefaultCalc == "" {
		pc.DefaultCalc = "fixed"
	}
	if !isOneOf(pc.DefaultCalc, validDefaultCalc...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid defaultCalc"})
		return
	}
	pc.ID = 0
	if err := database.DB.Create(&pc).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create component (code must be unique)"})
		return
	}
	c.JSON(http.StatusCreated, pc)
}

// payComponentPatch is UpdatePayComponent's body. Every field is optional and
// only the ones sent change: a PUT carrying just {"name":...} used to blank
// the code, type and calculation, and the booleans need pointers so false can
// be told apart from "not sent".
type payComponentPatch struct {
	Code          *string `json:"code"`
	Name          *string `json:"name"`
	ComponentType *string `json:"componentType"`
	Taxable       *bool   `json:"taxable"`
	IsBpjsBase    *bool   `json:"isBpjsBase"`
	DefaultCalc   *string `json:"defaultCalc"`
}

func UpdatePayComponent(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	var in payComponentPatch
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var pc models.PayComponent
	if err := database.DB.First(&pc, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Component not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update component"})
		return
	}
	updates := map[string]interface{}{}
	if in.Code != nil {
		pc.Code = *in.Code
		updates["code"] = pc.Code
	}
	if in.Name != nil {
		pc.Name = *in.Name
		updates["name"] = pc.Name
	}
	if in.ComponentType != nil {
		pc.ComponentType = *in.ComponentType
		updates["component_type"] = pc.ComponentType
	}
	if in.Taxable != nil {
		pc.Taxable = *in.Taxable
		updates["taxable"] = pc.Taxable
	}
	if in.IsBpjsBase != nil {
		pc.IsBpjsBase = *in.IsBpjsBase
		updates["is_bpjs_base"] = pc.IsBpjsBase
	}
	if in.DefaultCalc != nil {
		pc.DefaultCalc = *in.DefaultCalc
		updates["default_calc"] = pc.DefaultCalc
	}
	// The merged row must pass the same rules as a new one.
	if pc.Code == "" || pc.Name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code and name are required"})
		return
	}
	if !isOneOf(pc.ComponentType, validComponentType...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid componentType"})
		return
	}
	if !isOneOf(pc.DefaultCalc, validDefaultCalc...) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid defaultCalc"})
		return
	}
	if len(updates) > 0 {
		if err := database.DB.Model(&models.PayComponent{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update component"})
			return
		}
	}
	c.JSON(http.StatusOK, pc)
}

func DeletePayComponent(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	// Refused while employees carry it: there is no foreign key, and an
	// assignment left pointing at a deleted component no longer says whether
	// its amount is an earning or a deduction.
	var assigned int64
	if err := database.DB.Model(&models.EmployeeComponent{}).Where("component_id = ?", id).
		Count(&assigned).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete component"})
		return
	}
	if assigned > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "Component is still assigned to employees; remove those assignments first"})
		return
	}
	if err := database.DB.Delete(&models.PayComponent{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete component"})
		return
	}
	c.Status(http.StatusNoContent)
}

func ListEmployeeComponents(c *gin.Context) {
	userID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	items := make([]models.EmployeeComponent, 0)
	if err := database.DB.Where("user_id = ?", userID).Order("id").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list employee components"})
		return
	}
	c.JSON(http.StatusOK, items)
}

func AssignEmployeeComponent(c *gin.Context) {
	userID, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	var ec models.EmployeeComponent
	if err := c.ShouldBindJSON(&ec); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if ec.ComponentID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "componentId is required"})
		return
	}
	// The component's type says whether the amount is paid or withheld; a
	// negative amount would silently invert that.
	if ec.Amount < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount must not be negative"})
		return
	}
	if !validEffectiveRange(ec.EffectiveFrom, ec.EffectiveTo) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "effectiveTo must not be before effectiveFrom"})
		return
	}
	exists, err := payrollUserExists(userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assign component"})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "Employee not found"})
		return
	}
	var component int64
	if err := database.DB.Model(&models.PayComponent{}).Where("id = ?", ec.ComponentID).
		Count(&component).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assign component"})
		return
	}
	if component == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown componentId"})
		return
	}
	ec.ID = 0
	ec.UserID = userID
	if err := database.DB.Create(&ec).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assign component"})
		return
	}
	c.JSON(http.StatusCreated, ec)
}

func DeleteEmployeeComponent(c *gin.Context) {
	id, err := parseUintParam(c, "id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid id"})
		return
	}
	if err := database.DB.Delete(&models.EmployeeComponent{}, id).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete employee component"})
		return
	}
	c.Status(http.StatusNoContent)
}
